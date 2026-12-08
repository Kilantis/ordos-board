import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { parse, stringify } from "yaml";
import { opened } from "../testing/render";
import { start, stop, respondOnce } from "../testing/server";
import { intent } from "../api/api";
import { processStates } from "../api/configuration";

beforeEach(() => start());
afterEach(() => {
  stop();
  vi.restoreAllMocks();
});

test("renaming and reordering a state keeps the work that is in it", async () => {
  opened("/process");
  const step = await screen.findByRole("textbox", {
    name: "State name unready",
  });
  const before = await intent("ORD-43");
  expect(before.ok && before.value.state).toBe("unready");

  fireEvent.change(step, { target: { value: "Needs clarification" } });
  fireEvent.keyDown(
    screen.getByRole("button", { name: "Reorder Needs clarification" }),
    { key: "ArrowUp", altKey: true },
  );
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("Process saved.");

  const updated = await processStates();
  expect(updated.states.find((one) => one.key === "unready")?.name).toBe(
    "Needs clarification",
  );
  const after = await intent("ORD-43");
  expect(after.ok && after.value.state, "the work did not move").toBe(
    "unready",
  );
});

test("removing a state asks where its intents move, and can be undone", async () => {
  opened("/process");
  await screen.findByRole("textbox", { name: "State name unready" });
  fireEvent.click(screen.getByRole("button", { name: "Actions for unready" }));
  fireEvent.click(screen.getByRole("menuitem", { name: "Remove unready" }));
  expect(
    screen.queryByRole("textbox", { name: "State name unready" }),
  ).toBeNull();
  const move = await screen.findByRole("combobox", {
    name: "Move unready's intents to",
  });
  expect((move as HTMLSelectElement).value).not.toBe("unready");

  fireEvent.click(screen.getByRole("button", { name: "Undo" }));
  expect(
    screen.getByRole("textbox", { name: "State name unready" }),
  ).toBeDefined();
  expect(screen.queryByRole("combobox", { name: /Move unready/ })).toBeNull();
});

test("a refused save keeps the draft and displays the server error", async () => {
  opened("/process");
  await screen.findByRole("textbox", { name: "State name unready" });
  fireEvent.click(screen.getByRole("button", { name: "Actions for unready" }));
  fireEvent.click(screen.getByRole("menuitem", { name: "Remove unready" }));
  respondOnce("PUT", "/process", 409, {
    code: "CONFLICT",
    message: "a state still in use cannot be removed: unready",
  });
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText(/still in use/);
  expect(
    screen.queryByRole("textbox", { name: "State name unready" }),
  ).toBeNull();
  expect(
    (screen.getByRole("button", { name: "Save changes" }) as HTMLButtonElement)
      .disabled,
  ).toBe(false);
});

test("the process YAML renames a state without moving its work", async () => {
  opened("/process");
  await screen.findByRole("textbox", { name: "State name unready" });
  fireEvent.click(screen.getByRole("button", { name: "YAML" }));
  const box = screen.getByRole("textbox", {
    name: "Process YAML",
  }) as HTMLTextAreaElement;
  const original = box.value;
  fireEvent.change(box, {
    target: {
      value: original.replace("name: unready", "name: Awaiting input"),
    },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("Process saved.");
  const result = await intent("ORD-43");
  expect(result.ok && result.value.state).toBe("unready");
  const updated = await processStates();
  expect(updated.states.find((one) => one.key === "unready")?.name).toBe(
    "Awaiting input",
  );
});

test("removing a state from the YAML is refused; use the row menu instead", async () => {
  opened("/process");
  await screen.findByRole("textbox", { name: "State name unready" });
  fireEvent.click(screen.getByRole("button", { name: "YAML" }));
  const box = screen.getByRole("textbox", {
    name: "Process YAML",
  }) as HTMLTextAreaElement;
  const document = parse(box.value);
  document.steps = document.steps.filter(
    (s: { id: string }) => s.id !== "unready",
  );
  fireEvent.change(box, { target: { value: stringify(document) } });
  expect(
    (screen.getByRole("button", { name: "Save changes" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
  expect(screen.getByRole("alert").textContent).toContain("row menu");
});

test("process states can be reordered from the row menu and discarded", async () => {
  opened("/process");
  const before = await processStates();
  const first = before.states.filter((s) => !s.outside)[0];
  const second = before.states.filter((s) => !s.outside)[1];
  fireEvent.click(
    await screen.findByRole("button", { name: `Actions for ${first.name}` }),
  );
  expect(
    (screen.getByRole("menuitem", { name: "Move up" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
  fireEvent.click(screen.getByRole("menuitem", { name: "Move down" }));
  const order = () =>
    Array.from(
      document.querySelectorAll<HTMLInputElement>(".inline-step > input"),
    ).map((input) => input.value);
  expect(order().slice(0, 2)).toEqual([second.name, first.name]);
  fireEvent.click(screen.getByRole("button", { name: "Discard" }));
  expect(order().slice(0, 2)).toEqual([first.name, second.name]);
});
