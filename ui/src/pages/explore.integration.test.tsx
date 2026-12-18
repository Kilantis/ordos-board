import { expect, test } from "vitest";
import { fireEvent, screen, within, waitFor } from "@testing-library/react";
import { opened } from "../testing/render";
import { start, respondOnce } from "../testing/server";

test("activity is a flat notification feed with no author filter or search", async () => {
  start();
  respondOnce("GET", "/notifications", 200, {
    items: [
      {
        id: "n-1",
        kind: "intent.comment",
        intent: "ORD-42",
        summary: "A comment was added to ORD-42.",
        at: "2026-09-20T10:00:00.000Z",
      },
      {
        id: "n-2",
        kind: "topic.message",
        summary: "A reply was posted in a brainstorm.",
        at: "2026-09-20T09:00:00.000Z",
      },
    ],
  });
  opened("/activity");
  await screen.findByText("A comment was added to ORD-42.");
  expect(screen.getByText("A reply was posted in a brainstorm.")).toBeDefined();
  const timeline = document.querySelector(".timeline")! as HTMLElement;
  expect(within(timeline).getByRole("link", { name: /ORD-42/ })).toBeDefined();
  // The brainstorm notification has no intent, so it carries no link.
  expect(within(timeline).queryAllByRole("link")).toHaveLength(1);
  // The old author filter and free-text search are gone: /notifications
  // supports neither.
  expect(screen.queryByRole("combobox", { name: "Filter" })).toBeNull();
  expect(screen.queryByRole("searchbox")).toBeNull();
});

test("the dependencies page is removed from navigation", async () => {
  opened("/dependencies");
  const breadcrumb = await screen.findByRole("navigation", {
    name: "Breadcrumb",
  });
  const current = await within(breadcrumb).findByText("Roadmap");
  expect(current.closest('[aria-current="page"]')).not.toBeNull();
  expect(screen.queryByRole("link", { name: "Dependencies" })).toBeNull();
});

test("runs displays server-filtered results", async () => {
  start();
  const runsPage = {
    items: [
      {
        id: "run-ORD-42",
        intent: "ORD-42",
        branch: "intent/ORD-42",
        reported: "2026-09-20T10:00:00.000Z",
      },
      {
        id: "run-ORD-43",
        intent: "ORD-43",
        reported: "2026-09-20T09:00:00.000Z",
      },
    ],
  };
  respondOnce("GET", "/runs", 200, runsPage);
  opened("/runs");
  await screen.findByText("The docker runner");
  expect(screen.getByText("The kubernetes runner")).toBeDefined();
  // The old backlog/active/finished status filter is gone; only search remains.
  expect(screen.queryByRole("combobox", { name: "Filter" })).toBeNull();

  respondOnce("GET", "/runs", 200, { items: [runsPage.items[1]] });
  const search = screen.getByRole("searchbox", { name: "Search" });
  fireEvent.change(search, { target: { value: "ORD-43" } });
  fireEvent.keyDown(search, { key: "Enter" });
  await waitFor(() => {
    expect(screen.queryByText("The docker runner")).toBeNull();
    expect(screen.getByText("The kubernetes runner")).toBeDefined();
  });
});

test("execution detail identifies the intent and links back to executions", async () => {
  start();
  // Keep this execution independent of the fixture dependency graph.
  respondOnce("GET", "/intents/ORD-42/dependencies", 200, {
    after: [],
    before: [],
  });
  opened("/runs/ORD-42");
  await screen.findByRole("heading", { level: 1, name: "The docker runner" });
  expect(
    screen
      .getByRole("link", { name: "← Back to executions" })
      .getAttribute("href"),
  ).toBe("/runs");
});

test("runs shows what ordos is executing and links each run", async () => {
  start();
  respondOnce("GET", "/ordos/runs", 200, {
    address: "https://ordos.example.net",
    items: [
      {
        id: "run-7",
        workflow: "coding",
        state: "running",
        step: "implement",
        since: new Date(Date.now() - 300_000).toISOString(),
        steps: [
          { name: "plan", state: "done" },
          { name: "implement", state: "current" },
          { name: "review", state: "pending" },
        ],
        element: "ord-42",
        intent: "ORD-42",
        title: "The docker runner",
        url: "https://ordos.example.net/runs/run-7",
      },
      {
        id: "run-9",
        workflow: "review",
        state: "queued",
        since: new Date().toISOString(),
        element: "ord-99",
        url: "https://ordos.example.net/runs/run-9",
      },
    ],
  });
  opened("/runs");
  const section = (
    await screen.findByRole("heading", { name: "Running in ordos" })
  ).closest("section")!;
  const running = await within(section).findByRole("article", {
    name: "Run run-7",
  });
  expect(within(running).getByText("coding · implement")).toBeDefined();
  expect(within(running).getByText("1 / 3 steps done")).toBeDefined();
  expect(
    within(running).getByRole("link", { name: /ORD-42/ }).getAttribute("href"),
  ).toBe("/intents/ORD-42");
  expect(
    within(running)
      .getByRole("link", { name: "Open run-7 in ordos" })
      .getAttribute("href"),
  ).toBe("https://ordos.example.net/runs/run-7");
  // ordos may run for an intent this board does not hold.
  const unknown = within(section).getByRole("article", { name: "Run run-9" });
  expect(within(unknown).getByText("intent/ord-99")).toBeDefined();
  expect(within(unknown).getByText("Not started")).toBeDefined();
});

test("runs says why ordos cannot be read and keeps the reported runs", async () => {
  start();
  respondOnce("GET", "/ordos/runs", 200, {
    address: "https://ordos.example.net",
    problem: "ordos could not be reached: connection refused",
    items: [],
  });
  opened("/runs");
  await screen.findByText(
    "ordos cannot be read: ordos could not be reached: connection refused",
  );
  expect(await screen.findByText("The docker runner")).toBeDefined();
});
