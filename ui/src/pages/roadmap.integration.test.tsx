import { respondOnce } from "../testing/server";
import { beforeEach, expect, test, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { allows, start } from "../testing/server";
import {
  closeIntent,
  createIntent,
  intent,
  roadmap,
  roadmapTopic,
  topics,
} from "../api/api";
beforeEach(() => localStorage.removeItem("ordos-board-read-v1"));
const order = () =>
  Array.from(document.querySelectorAll(".roadmap-title strong")).map(
    (e) => e.textContent,
  );
test("clicking the mobile reorder menu surface keeps the roadmap open", async () => {
  const router = opened("/roadmap");
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: query.includes("max-width"),
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  fireEvent.click(await screen.findByRole("button", { name: "Reorder ORD-42" }));
  fireEvent.click(await screen.findByRole("menu", { name: "Reorder ORD-42" }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/roadmap");
    expect(document.querySelector('[data-page="intent"]')).toBeNull();
    expect(screen.getByRole("menu", { name: "Reorder ORD-42" })).toBeDefined();
  });
});
test("roadmap filters as field:value tags, combined with AND", async () => {
  opened("/roadmap");
  await screen.findByText("The docker runner");
  expect(
    within(screen.getByRole("navigation", { name: "Breadcrumb" }))
      .getByText("Roadmap")
      .closest('[aria-current="page"]'),
  ).not.toBeNull();
  expect(document.querySelectorAll("tbody tr")).toHaveLength(12);
  expect(screen.queryByRole("button", { name: "Reset" })).toBeNull();
  expect(screen.queryByRole("combobox", { name: "Search in" })).toBeNull();

  const filter = screen.getByRole("combobox", { name: "Filter" });
  const addFilter = () =>
    fireEvent.submit(
      screen.getByLabelText("Filter", { exact: true }).closest("form")!,
    );

  // A colon-less entry searches every field, the default.
  fireEvent.change(filter, { target: { value: "one container per job" } });
  addFilter();
  await waitFor(() =>
    expect(document.querySelectorAll("tbody tr")).toHaveLength(1),
  );
  fireEvent.click(
    screen.getByRole("button", { name: /Remove filter Search:/ }),
  );
  await waitFor(() =>
    expect(document.querySelectorAll("tbody tr")).toHaveLength(12),
  );

  // The filter is a state's key; what it is called is what the tag shows.
  fireEvent.change(filter, { target: { value: "state:in-code" } });
  addFilter();
  await waitFor(() => expect(order()).toEqual(["The hooks face"]));
  expect(screen.getByText(/State:/)).toBeDefined();
  fireEvent.click(screen.getByRole("button", { name: /Remove filter State:/ }));
  await waitFor(() => expect(order()).toHaveLength(12));

  // A state value the field does not offer is refused, not sent.
  fireEvent.change(filter, { target: { value: "state:archived" } });
  addFilter();
  expect(screen.getByRole("alert").textContent).toContain("archived");
  expect(order()).toHaveLength(12);
});
test("the order toggle switches between priority and updated, disabling reorder", async () => {
  opened("/roadmap");
  await screen.findByText("The docker runner");
  const initial = order();
  expect(
    (screen.getByRole("button", { name: "Reorder ORD-42" }) as HTMLButtonElement)
      .disabled,
  ).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Recently updated" }));
  await waitFor(() =>
    expect(
      screen
        .getByRole("button", { name: "Recently updated" })
        .getAttribute("aria-pressed"),
    ).toBe("true"),
  );
  await waitFor(() =>
    expect(
      (
        screen.getByRole("button", {
          name: "Reorder ORD-42",
        }) as HTMLButtonElement
      ).disabled,
    ).toBe(true),
  );
  fireEvent.click(screen.getByRole("button", { name: "Priority order" }));
  await waitFor(() => expect(order()).toEqual(initial));
  await waitFor(() =>
    expect(
      (
        screen.getByRole("button", {
          name: "Reorder ORD-42",
        }) as HTMLButtonElement
      ).disabled,
    ).toBe(false),
  );
});
test("a row opens its intent directly, including an unwritten idea", async () => {
  opened("/roadmap?query=retry");
  const title = await screen.findByText("The retry policy");
  fireEvent.click(title);
  await screen.findByRole("heading", { name: "The retry policy" });
  expect(screen.getByRole("tab", { name: "Intent" })).toBeDefined();
  fireEvent.click(screen.getByRole("tab", { name: "Proof" }));
  await screen.findByText("No proof recorded yet.");
});
test("keyboard reorder changes the project order", async () => {
  opened("/roadmap");
  const handle = await screen.findByRole("button", { name: "Reorder ORD-31" });
  fireEvent.keyDown(handle, { key: "ArrowDown", altKey: true });
  await waitFor(() => expect(order()[0]).toBe("The run store"));
  const result = await roadmap();
  expect(result.ok && result.value.items[1].intent).toBe("ORD-31");
});
test("the closed and pending filters narrow the roadmap", async () => {
  opened("/roadmap");
  await screen.findByText("The docker runner");
  const row = screen.getByText("The docker runner").closest("tr")!;
  expect(within(row).getByLabelText("Pending")).toBeDefined();
  // None of the fixture intents are closed, so filtering to closed intents
  // empties the table; unchecking restores it.
  const closed = screen.getByRole("checkbox", { name: "Closed" });
  fireEvent.click(closed);
  await waitFor(() =>
    expect(document.querySelectorAll("tbody tr")).toHaveLength(0),
  );
  expect((closed as HTMLInputElement).checked).toBe(true);
  fireEvent.click(closed);
  await screen.findByText("The docker runner");
  expect((closed as HTMLInputElement).checked).toBe(false);
});
test("roadmap discussion persists separately from free topics", async () => {
  opened("/roadmap");
  await screen.findByText("The docker runner");
  const box = await screen.findByRole("textbox", { name: "Your message" });
  fireEvent.change(box, {
    target: { value: "Prioritize the runner this week" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Comment" }));
  await within(screen.getByRole("log")).findByText(
    "Prioritize the runner this week",
  );
  // The roadmap's discussion is a brainstorm of its own on the board, and the
  // brainstorming screen leaves it out of the list of free ones.
  const kept = await roadmapTopic();
  expect(kept.messages.at(-1)?.body).toBe("Prioritize the runner this week");
  expect((await topics()).items.some((one) => one.id === "roadmap")).toBe(
    false,
  );
});
test("pagination reads successive cursors and filtering returns to page one", async () => {
  // The default page size is 20; the 12 fixture items plus 9 more spill one
  // item onto a second page.
  start();
  for (let i = 0; i < 9; i++) {
    const written = await createIntent(`Extra ${i}`, "fills the page");
    expect(written.ok).toBe(true);
  }
  opened("/roadmap");
  await screen.findByText("The docker runner");
  expect(document.querySelectorAll("tbody tr")).toHaveLength(20);
  expect(screen.getByText("Page 1")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Next" }));
  await waitFor(() =>
    expect(document.querySelectorAll("tbody tr")).toHaveLength(1),
  );
  fireEvent.change(screen.getByRole("combobox", { name: "Filter" }), {
    target: { value: "docker" },
  });
  fireEvent.submit(
    screen.getByLabelText("Filter", { exact: true }).closest("form")!,
  );
  await screen.findByText("The docker runner");
  expect(screen.getByText("Page 1")).toBeTruthy();
  expect(
    (screen.getByRole("button", { name: "Previous" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
});

test("an intent can be written from the roadmap", async () => {
  opened("/roadmap");
  await screen.findByText("The docker runner");
  fireEvent.click(screen.getByRole("button", { name: "Add intent" }));

  expect(
    screen.queryByRole("textbox", { name: "New intent identifier" }),
  ).toBeNull();
  fireEvent.change(screen.getByRole("textbox", { name: "New intent title" }), {
    target: { value: "Write the release notes" },
  });
  fireEvent.change(
    screen.getByRole("textbox", { name: "What somebody wants" }),
    {
      target: { value: "a page somebody can read before upgrading" },
    },
  );
  fireEvent.click(screen.getByRole("button", { name: "Add to the roadmap" }));

  await screen.findByText("Write the release notes");
  const listed = await roadmap();
  const created =
    listed.ok &&
    listed.value.items.find((i) => i.title === "Write the release notes");
  expect(created && created.state, "the state the process starts in").toBe(
    "parked",
  );
  const written = created && (await intent(created.intent));
  expect(written && written.ok && written.value.title).toBe(
    "Write the release notes",
  );
});

test("a rejected intent creation displays the server error", async () => {
  opened("/roadmap");
  await screen.findByText("The docker runner");
  fireEvent.click(screen.getByRole("button", { name: "Add intent" }));
  fireEvent.change(screen.getByRole("textbox", { name: "New intent title" }), {
    target: { value: "Another one" },
  });
  respondOnce("POST", "/intents", 409, {
    code: "CONFLICT",
    message: "an intent with this identifier already exists",
  });
  fireEvent.click(screen.getByRole("button", { name: "Add to the roadmap" }));
  // The roadmap says what the board refused, beside the form that was refused.
  const refused = await screen.findAllByRole("alert");
  expect(refused.map((one) => one.textContent).join(" ")).toContain(
    "no longer allowed",
  );
  expect(screen.getAllByText("The docker runner").length).toBeGreaterThan(0);
});

test("a reader is not offered the intent it cannot write", async () => {
  start();
  allows("intents.list", "intents.get", "intents.comments.list");
  opened("/roadmap");
  await screen.findByText("The docker runner");
  expect(screen.queryByRole("button", { name: "Add intent" })).toBeNull();
});

test("returning from an intent restores the server cursor", async () => {
  start();
  for (let i = 0; i < 9; i++) {
    const written = await createIntent(
      `Cursor item ${i}`,
      "fills the next page",
    );
    expect(written.ok).toBe(true);
  }
  opened("/roadmap");
  await screen.findByText("The docker runner");
  expect(screen.getByText("Page 1")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Next" }));
  const last = await screen.findByText("Cursor item 8");
  expect(screen.getByText("Page 2")).toBeTruthy();
  fireEvent.click(last);
  await screen.findByRole("heading", { name: "Cursor item 8" });
  fireEvent.click(
    within(screen.getByRole("navigation", { name: "Breadcrumb" })).getByRole(
      "link",
      { name: "Roadmap" },
    ),
  );
  await screen.findByText("Cursor item 8");
  expect(screen.queryByText("The docker runner")).toBeNull();
  expect(screen.getByText("Page 2")).toBeTruthy();
  expect(
    (screen.getByRole("button", { name: "Previous" }) as HTMLButtonElement)
      .disabled,
  ).toBe(false);
});

test("keyboard reorder uses global priority positions when closed rows are hidden", async () => {
  start();
  await closeIntent("ORD-31");
  opened("/roadmap");
  const handle = await screen.findByRole("button", { name: "Reorder ORD-38" });
  fireEvent.keyDown(handle, { key: "ArrowDown", altKey: true });
  await waitFor(() => expect(order()[0]).toBe("The docker runner"));
});

test.each([
  ["ArrowDown", "ORD-38"],
  ["ArrowUp", "ORD-43"],
])(
  "%s on %s passes a hidden closed neighbour",
  async (key, moving) => {
    start();
    await closeIntent("ORD-42");
    opened("/roadmap");
    const handle = await screen.findByRole("button", {
      name: `Reorder ${moving}`,
    });
    expect(order().slice(0, 3)).toEqual([
      "The process loader and validator",
      "The run store",
      "The kubernetes runner",
    ]);
    fireEvent.keyDown(handle, { key, altKey: true });
    await waitFor(() =>
      expect(order().slice(0, 3)).toEqual([
        "The process loader and validator",
        "The kubernetes runner",
        "The run store",
      ]),
    );
  },
);

test("list-only access does not offer restricted intent links", async () => {
  start();
  allows("intents.list");
  opened("/roadmap");
  const title = await screen.findByText("The docker runner");
  expect(title.closest("a")).toBeNull();
  expect(screen.queryByRole("link", {name:"Board view"})).toBeNull();
});
