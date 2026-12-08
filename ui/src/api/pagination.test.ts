import { afterEach, expect, test, vi } from "vitest";
import { roadmap, reorder } from "./api";
import { topics } from "./topics";

afterEach(() => vi.unstubAllGlobals());

test("roadmap requests one filtered page and preserves its continuation", async () => {
  const fetch = vi.fn(
    async (_input: RequestInfo | URL) =>
      new Response(
        JSON.stringify({
          items: [],
          updatedAt: "now",
          next: "next-position",
        }),
      ),
  );
  vi.stubGlobal("fetch", fetch);
  const result = await roadmap({
    cursor: "previous-position",
    size: 10,
    query: "build",
    state: "review",
    order: "updated",
    pending: true,
  });
  expect(result.ok && result.value?.items).toEqual([]);
  expect(result.ok && result.value?.next).toBe("next-position");
  expect(fetch).toHaveBeenCalledTimes(1);
  const address = new URL(
    String(fetch.mock.calls[0]?.[0]),
    "http://board.test",
  );
  expect(Object.fromEntries(address.searchParams)).toEqual({
    cursor: "previous-position",
    limit: "10",
    search: "build",
    order: "updated",
    state: "review",
    pending: "true",
  });
});

test("brainstorm lists load previews without fetching conversations or archives", async () => {
  const fetch = vi.fn(
    async (_input: RequestInfo | URL) =>
      new Response(
        JSON.stringify({
          items: [
            {
              id: "topic",
              title: "Idea",
              archived: false,
              unread: 1,
              updatedAt: "now",
              preview: "Latest reply",
            },
          ],
          next: "next-topic",
        }),
      ),
  );
  vi.stubGlobal("fetch", fetch);
  const result = await topics({ cursor: "previous-topic", search: "reply" });
  expect(result.items[0]?.preview).toBe("Latest reply");
  expect(result.next).toBe("next-topic");
  expect(fetch).toHaveBeenCalledTimes(1);
});

test("reordering does not load the roadmap collection", async () => {
  const fetch = vi.fn(async (_input: RequestInfo | URL) => new Response("{}"));
  vi.stubGlobal("fetch", fetch);
  expect((await reorder("ORD-42", 30)).ok).toBe(true);
  expect(fetch).toHaveBeenCalledTimes(1);
});
