import { afterEach, expect, test, vi } from "vitest";
import { ApiFailure, readAll, setCSRFToken, read, write } from "./http";

afterEach(() => vi.unstubAllGlobals());

/** Return the supplied responses in order, repeating the last one. */
function stubResponses(...responses: [unknown, number?][]) {
  const requests: { url: string; init: RequestInit | undefined }[] = [];
  const queue = [...responses];
  vi.stubGlobal("fetch", (url: string, init?: RequestInit) => {
    requests.push({ url, init });
    const [body, status = 200] = queue.length > 1 ? queue.shift()! : queue[0];
    return Promise.resolve(
      new Response(status === 204 ? null : JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      }),
    );
  });
  return requests;
}

test("a read goes to the board that served the page, with its session", async () => {
  const requests = stubResponses([{ items: [] }]);
  await read("/topics", { query: { limit: 50, search: "", archived: false } });
  expect(
    requests[0].url,
    "empty filters are omitted; explicit false is preserved",
  ).toBe("/api/v1/topics?limit=50&archived=false");
  expect(requests[0].init?.credentials).toBe("same-origin");
  expect(requests[0].init?.redirect, "a redirect is not this board").toBe("error");
});

test("writes include the CSRF token and reads omit it", async () => {
  setCSRFToken("a-token");
  const requests = stubResponses([{}]);
  await write("PUT", "/intents/ORD-1/state", { body: { state: "parked" } });
  await read("/intents");
  expect(new Headers(requests[0].init?.headers).get("X-CSRF-Token")).toBe(
    "a-token",
  );
  expect(new Headers(requests[1].init?.headers).get("X-CSRF-Token")).toBeNull();
});

test("a failure keeps its code, its message and its fields", async () => {
  stubResponses([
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
  const rejection = await write("PUT", "/intents/ORD-1/state", {
    body: {},
  }).catch((thrown: unknown) => thrown);
  expect(rejection).toBeInstanceOf(ApiFailure);
  const failure = rejection as ApiFailure;
  expect(failure.message).toBe("field state: the process does not configure this state");
  expect(failure.code).toBe("INVALID_ARGUMENT");
  expect(failure.args.state).toBe("reviewing");
  expect(failure.fields[0].field).toBe("state");
  expect(failure.status).toBe(400);
});

test("an expired session preserves the FORBIDDEN error code", async () => {
  stubResponses([
    { code: "FORBIDDEN", message: "invalid or expired credentials" },
    403,
  ]);
  const failure = (await read("/intents").catch(
    (thrown: unknown) => thrown,
  )) as ApiFailure;
  expect(failure.code).toBe("FORBIDDEN");
});

test("a network failure reports UNREACHABLE", async () => {
  vi.stubGlobal("fetch", () => Promise.reject(new TypeError("network")));
  const failure = (await read("/intents").catch(
    (thrown: unknown) => thrown,
  )) as ApiFailure;
  expect(failure.code).toBe("UNREACHABLE");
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

test.each([200, 502])(
  "an unreadable HTTP %i response is a failure",
  async (status) => {
    vi.stubGlobal("fetch", () =>
      Promise.resolve(new Response("<html>gateway</html>", { status })),
    );
    const failure = (await read("/intents").catch(
      (thrown: unknown) => thrown,
    )) as ApiFailure;
    expect(failure.status).toBe(status);
    expect(failure.code).toBe("INTERNAL");
  },
);

test("a 204 response resolves to undefined", async () => {
  stubResponses([null, 204]);
  await expect(write("DELETE", "/topics/one")).resolves.toBeUndefined();
});

test("reading a collection follows the board's pages", async () => {
  const requests: string[] = [];
  const pages = [
    { items: [{ id: "one" }], next: "cursor-2" },
    { items: [{ id: "two" }], next: "cursor-3" },
    { items: [{ id: "three" }] },
  ];
  vi.stubGlobal("fetch", (url: string) => {
    requests.push(url);
    return Promise.resolve(
      new Response(JSON.stringify(pages[requests.length - 1]), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
  });
  const collected = await readAll<{ id: string }>("/users");
  expect(collected.map((one) => one.id)).toEqual(["one", "two", "three"]);
  expect(requests[1]).toContain("after=cursor-2");
  expect(requests[2]).toContain("after=cursor-3");
});

test("reading a collection stops after 50 pages even if the server keeps returning a cursor", async () => {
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
