import { afterEach, expect, test, vi } from "vitest";
import { topic } from "./topics";

afterEach(() => vi.unstubAllGlobals());

test("another user's message is not an automated reply", async () => {
  vi.stubGlobal(
    "fetch",
    async (url: string) =>
      new Response(
        JSON.stringify(
          url.includes("/comments")
            ? {
                items: [
                  {
                    id: "human",
                    author: { account: "alice", name: "Alice", kind: "user" },
                    mine: false,
                    text: "A colleague's reply",
                    at: "2026-09-09T10:00:00Z",
                  },
                  {
                    id: "bot",
                    author: { account: "ordos", name: "ordos", kind: "service" },
                    mine: false,
                    text: "An automated reply",
                    at: "2026-09-09T10:01:00Z",
                  },
                ].reverse(),
              }
            : {
                id: "discussion",
                title: "Discussion",
                archived: false,
                unread: 2,
                updatedAt: "2026-09-09T10:01:00Z",
              },
        ),
        { headers: { "Content-Type": "application/json" } },
      ),
  );
  const result = await topic("discussion");
  expect(
    result.messages.map(({ id, mine, automated }) => ({ id, mine, automated })),
  ).toEqual([
    { id: "human", mine: false, automated: false },
    { id: "bot", mine: false, automated: true },
  ]);
});
