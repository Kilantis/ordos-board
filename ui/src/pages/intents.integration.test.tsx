import { start, respondOnce } from "../testing/server";
import { beforeEach, expect, test, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { closeIntent, intent } from "../api/api";
beforeEach(() => {
  HTMLElement.prototype.scrollIntoView = vi.fn();
});
test("a failed process request reports the error instead of loading forever", async () => {
  start();
  respondOnce("GET", "/process", 503, {
    code: "UNREACHABLE",
    message: "temporary failure",
  });
  opened("/intents");
  await screen.findByText("Could not reach the server. Please try again.");
  expect(screen.queryByText("Loading process…")).toBeNull();
});
test("intents shows a kanban column per configured state", async () => {
  opened("/intents");
  const review = await screen.findByRole("region", { name: "at review" });
  await within(review).findByText("The docker runner");
  expect(screen.getByRole("region", { name: "parked" })).toBeDefined();
});
test("kanban filters work and cards change state", async () => {
  opened("/intents");
  await screen.findByText("The hooks face");
  fireEvent.change(screen.getByRole("searchbox", { name: "Search" }), {
    target: { value: "ORD-44" },
  });
  fireEvent.keyDown(screen.getByRole("searchbox", { name: "Search" }), {
    key: "Enter",
  });
  await waitFor(() =>
    expect(screen.queryByText("The docker runner")).toBeNull(),
  );
  fireEvent.click(await screen.findByRole("combobox", { name: "Move ORD-44" }));
  fireEvent.click(screen.getByRole("option", { name: "parked" }));
  await waitFor(() =>
    expect(
      within(screen.getByRole("region", { name: "parked" })).getByText(
        "The hooks face",
      ),
    ).toBeDefined(),
  );
  const result = await intent("ORD-44");
  expect(result.ok && result.value.state).toBe("parked");
});

test("kanban can show several chosen columns and restore all", async () => {
  localStorage.removeItem("ordos-board-kanban-hidden-columns");
  opened("/intents");
  await screen.findByRole("region", { name: "at review" });
  const picker = screen.getByRole("button", { name: "Columns" });
  fireEvent.click(picker);
  const options = within(
    screen.getByRole("group", { name: "Visible columns" }),
  );
  fireEvent.click(options.getByRole("button", { name: "Hide all" }));
  expect(screen.queryByRole("region", { name: "at review" })).toBeNull();
  fireEvent.click(options.getByRole("button", { name: "at review" }));
  fireEvent.click(options.getByRole("button", { name: "parked" }));
  expect(document.querySelectorAll(".kanban-column")).toHaveLength(2);
  expect(screen.getByRole("region", { name: "at review" })).toBeDefined();
  expect(screen.getByRole("region", { name: "parked" })).toBeDefined();
  expect(
    JSON.parse(localStorage.getItem("ordos-board-kanban-hidden-columns") ?? "[]"),
  ).not.toContain("at review");
  fireEvent.click(options.getByRole("button", { name: "Show all" }));
  expect(document.querySelectorAll(".kanban-column").length).toBeGreaterThan(2);
  fireEvent.pointerDown(document.body);
  expect(screen.queryByRole("dialog", { name: "Columns" })).toBeNull();
  fireEvent.click(picker);
  fireEvent.keyDown(screen.getByRole("dialog", { name: "Columns" }), {
    key: "Escape",
  });
  expect(screen.queryByRole("dialog", { name: "Columns" })).toBeNull();
  expect(document.activeElement).toBe(picker);
  localStorage.removeItem("ordos-board-kanban-hidden-columns");
});

test("a closed intent cannot be moved from the kanban", async () => {
  start();
  const closed = await closeIntent("ORD-44");
  expect(closed.ok).toBe(true);
  opened("/intents");
  const select = (await screen.findByRole("combobox", {
    name: "Move ORD-44",
  })) as HTMLSelectElement;
  expect(select.disabled).toBe(true);
  expect((select.closest("article") as HTMLElement).draggable).toBe(false);
});

test("board and list links preserve shared intent filters", async () => {
  opened("/intents?query=hooks&pending=true");
  const list = await screen.findByRole("link", { name: "List view" });
  const destination = new URL(list.getAttribute("href")!, "http://localhost");
  expect(destination.pathname).toBe("/roadmap");
  expect(destination.searchParams.get("query")).toBe("hooks");
  expect(destination.searchParams.get("pending")).toBe("true");
  fireEvent.click(list);
  const board = await screen.findByRole("link", { name: "Board view" });
  fireEvent.click(board);
  await screen.findByRole("link", { name: "List view" });
  expect(
    (
      screen.getByRole("checkbox", {
        name: "Needs attention",
      }) as HTMLInputElement
    ).checked,
  ).toBe(true);
  expect(
    (screen.getByRole("searchbox", { name: "Search" }) as HTMLInputElement)
      .value,
  ).toBe("hooks");
});
