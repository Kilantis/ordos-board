import { afterEach, expect, test, vi } from "vitest";
import { comment, createIntent, dependOn, move, removeDependency, writeIntent } from "./api";
import { startBrainstorm } from "./topics";

afterEach(() => vi.unstubAllGlobals());

test.each([
  ["create intent", () => createIntent("Title", "Want")],
  ["comment", () => comment("ORD-1", "Reply", [])],
  ["edit document", () => writeIntent("ORD-1", { title: "Title", want: "Want" })],
  ["transition", () => move("ORD-1", "review", "coding")],
] as const)("%s reports a successful write without requiring unrelated read permissions", async (_, mutate) => {
  const fetch = vi.fn(async (_url: RequestInfo | URL, init?: RequestInit) =>
    init?.method === "GET"
      ? new Response(JSON.stringify({ code: "INSUFFICIENT_PERMISSION", message: "read denied" }), { status: 403 })
      : new Response(JSON.stringify({ id: "ORD-1", title: "Title" })),
  );
  vi.stubGlobal("fetch", fetch);
  expect((await mutate()).ok).toBe(true);
  expect(fetch).toHaveBeenCalledTimes(1);
});

test("starting a brainstorm does not require a follow-up conversation read", async () => {
  const fetch = vi.fn(async () => new Response(JSON.stringify({ id: "idea-1" })));
  vi.stubGlobal("fetch", fetch);
  expect((await startBrainstorm("Idea")).id).toBe("idea-1");
  expect(fetch).toHaveBeenCalledTimes(1);
});

test.each([dependOn, removeDependency])("dependency read failures remain structured results", async (mutate) => {
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify({ code: "INSUFFICIENT_PERMISSION", message: "denied" }), { status: 403 }));
  expect(await mutate("ORD-1", "ORD-2")).toMatchObject({ ok: false, error: { code: "INSUFFICIENT_PERMISSION" } });
});

test("transitions send the observed state and preserve a conflict response", async () => {
  const fetch = vi.fn(async (_url: RequestInfo | URL, _init?: RequestInit) => new Response(JSON.stringify({ code: "CONFLICT", message: "state changed" }), { status: 409 }));
  vi.stubGlobal("fetch", fetch);
  expect(await move("ORD-1", "review", "coding")).toMatchObject({ ok: false, error: { code: "CONFLICT" } });
  expect(JSON.parse(String(fetch.mock.calls[0][1]?.body))).toEqual({ state: "review", from: "coding" });
});
