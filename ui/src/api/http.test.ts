import { afterEach, expect, test, vi } from "vitest";
import { ApiFailure, readAll, setCSRFToken, read, write } from "./http";

afterEach(() => vi.unstubAllGlobals());

/** answered installs a board that answers whatever a test hands it. */
function answered(...responses: [unknown, number?][]) {
  const asked: { url: string; init: RequestInit | undefined }[] = [];
  const queue = [...responses];
  vi.stubGlobal("fetch", (url: string, init?: RequestInit) => {
    asked.push({ url, init });
    const [body, status = 200] = queue.length > 1 ? queue.shift()! : queue[0];
    return Promise.resolve(
      new Response(status === 204 ? null : JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      }),
    );
  });
  return asked;
}

test("a read goes to the board that served the page, with its session", async () => {
  const asked = answered([{ items: [] }]);
  await read("/topics", { query: { limit: 50, search: "", archived: false } });
  expect(
    asked[0].url,
    "empty filters are omitted; explicit false is preserved",
  ).toBe("/api/v1/topics?limit=50&archived=false");
  expect(asked[0].init?.credentials).toBe("same-origin");
  expect(asked[0].init?.redirect, "a redirect is not this board").toBe("error");
});

// A change carries the token the board issued with the session: the cookie
// travels on its own, and the token is what says the request came from here.
test("a change carries the session token and a read does not", async () => {
  setCSRFToken("a-token");
  const asked = answered([{}]);
  await write("PUT", "/intents/ORD-1/state", { body: { state: "parked" } });
  await read("/intents");
  expect(new Headers(asked[0].init?.headers).get("X-CSRF-Token")).toBe(
    "a-token",
  );
  expect(new Headers(asked[1].init?.headers).get("X-CSRF-Token")).toBeNull();
});

test("a refusal keeps its code, its message and its fields", async () => {
  answered([
    {
      code: "INVALID_ARGUMENT",
      message: "field state: the process does not configure this state",
      args: { state: "reviewing" },
      details: [
        {
          type: "field_violations",
          field: "state",
          description: "want a configured process state",
        },
      ],
    },
    400,
  ]);
  const refusal = await write("PUT", "/intents/ORD-1/state", {
    body: {},
  }).catch((thrown: unknown) => thrown);
  expect(refusal).toBeInstanceOf(ApiFailure);
  const failure = refusal as ApiFailure;
  expect(failure.code).toBe("INVALID_ARGUMENT");
  expect(failure.args.state).toBe("reviewing");
  expect(failure.fields[0].field).toBe("state");
  expect(failure.status).toBe(400);
});

// A session that has expired is a refusal like any other: the interface shows
// it rather than pretending the board answered something.
test("an expired session is a refusal the interface can read", async () => {
  answered([
    { code: "FORBIDDEN", message: "invalid or expired credentials" },
    403,
  ]);
  const refusal = (await read("/intents").catch(
    (thrown: unknown) => thrown,
  )) as ApiFailure;
  expect(refusal.code).toBe("FORBIDDEN");
});

// A board that cannot be reached is not a board answering nonsense.
test("a board that cannot be reached says so", async () => {
  vi.stubGlobal("fetch", () => Promise.reject(new TypeError("network")));
  const refusal = (await read("/intents").catch(
    (thrown: unknown) => thrown,
  )) as ApiFailure;
  expect(refusal.code).toBe("UNREACHABLE");
});

test("a connection lost while reading the body is a transport failure", async () => {
  vi.stubGlobal("fetch", () => Promise.resolve(new Response(
    new ReadableStream({
      start(controller) {
        controller.error(new TypeError("connection closed"));
      },
    }),
  )));
  await expect(read("/intents")).rejects.toMatchObject({
    name: "ApiFailure",
    code: "UNREACHABLE",
  });
});

// An answer that is not the JSON it claims to be is a failure, not a value.
test.each([200, 502])(
  "an unreadable HTTP %i response is a failure",
  async (status) => {
    vi.stubGlobal("fetch", () =>
      Promise.resolve(new Response("<html>gateway</html>", { status })),
    );
    const refusal = (await read("/intents").catch(
      (thrown: unknown) => thrown,
    )) as ApiFailure;
    expect(refusal.status).toBe(status);
    expect(refusal.code).toBe("INTERNAL");
  },
);

test("nothing is expected back from an answer with no content", async () => {
  answered([null, 204]);
  await expect(write("DELETE", "/topics/one")).resolves.toBeUndefined();
});

// A list is read a page at a time, following the board's own cursor.
test("reading a collection follows the board's pages", async () => {
  const asked: string[] = [];
  const pages = [
    { items: [{ id: "one" }], next: "cursor-2" },
    { items: [{ id: "two" }], next: "cursor-3" },
    { items: [{ id: "three" }] },
  ];
  vi.stubGlobal("fetch", (url: string) => {
    asked.push(url);
    return Promise.resolve(
      new Response(JSON.stringify(pages[asked.length - 1]), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
  });
  const collected = await readAll<{ id: string }>("/users");
  expect(collected.map((one) => one.id)).toEqual(["one", "two", "three"]);
  expect(asked[1]).toContain("after=cursor-2");
  expect(asked[2]).toContain("after=cursor-3");
});

// A board that keeps handing back a cursor does not keep the interface asking
// forever.
test("reading a collection stops rather than looping", async () => {
  vi.stubGlobal("fetch", () =>
    Promise.resolve(
      new Response(JSON.stringify({ items: [{ id: "one" }], next: "again" }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    ),
  );
  await expect(readAll("/users")).rejects.toThrow("50-page loading limit");
});
