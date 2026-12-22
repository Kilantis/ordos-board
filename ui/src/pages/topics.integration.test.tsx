import { afterEach, beforeEach, expect, test } from "vitest";
import { fireEvent, screen, within, waitFor } from "@testing-library/react";
import { opened } from "../testing/render";
import { topic, replyToTopic } from "../api/topics";
import { topics } from "../api/api";
import { allows, start, stop } from "../testing/server";
beforeEach(() => sessionStorage.clear());
afterEach(() => {
  sessionStorage.clear();
  stop();
});
test("readers explicitly acknowledge a brainstorm without posting a reply", async () => {
  start();
  allows("topics.list", "topics.get", "topics.comments.list");
  opened("/brainstorming/project-direction");
  const mark = await screen.findByRole("button", { name: "Mark all read" });
  expect((await topic("project-direction")).unread).toBeGreaterThan(0);
  expect((mark as HTMLButtonElement).disabled).toBe(false);
  fireEvent.click(mark);
  await waitFor(() => expect((mark as HTMLButtonElement).disabled).toBe(true));
  expect((await topic("project-direction")).unread).toBe(0);
});
test("sending the first message creates and opens a brainstorm", async () => {
  opened("/topics");
  const create = await screen.findByRole("button", {name:"Start a brainstorm"});
  expect(screen.queryByRole("textbox", {name:"Start a brainstorm"})).toBeNull();
  fireEvent.click(create);
  const first = await screen.findByRole("textbox", {
    name: "Start a brainstorm",
  });
  fireEvent.change(first, {
    target: { value: "How do we guide a first intent?" },
  });
  expect((await topics()).items.length).toBe(2);
  fireEvent.click(screen.getByRole("button", { name: "Send first message" }));
  await screen.findByRole("heading", {
    name: "How do we guide a first intent?",
  });
  const log = screen.getByRole("log", { name: "Discussion messages" });
  await within(log).findByText("How do we guide a first intent?");
  const started = (await topics()).items.find(
    (one) => one.title === "How do we guide a first intent?",
  );
  expect((await topic(started!.id)).messages.map((one) => one.mine)).toEqual([
    true,
  ]);
});
test("drafts follow their topic and archiving preserves the conversation", async () => {
  opened("/topics/project-direction");
  fireEvent.change(
    await screen.findByRole("textbox", { name: "Your message" }),
    { target: { value: "Keep this draft" } },
  );
  fireEvent.click(screen.getByRole("button",{name:"Back to brainstorms"}));
  fireEvent.click(
    await screen.findByRole("link", { name: /Make reviewing work easier/ }),
  );
  await screen.findByRole("heading", { name: "Make reviewing work easier" });
  fireEvent.click(screen.getByRole("button",{name:"Back to brainstorms"}));
  fireEvent.click(
    await screen.findByRole("link", { name: /What should ordos-board help us decide/ }),
  );
  await screen.findByRole("heading", {
    name: "What should ordos-board help us decide?",
  });
  expect(
    (
      screen.getByRole("textbox", {
        name: "Your message",
      }) as HTMLTextAreaElement
    ).value,
  ).toBe("Keep this draft");
  fireEvent.click(screen.getByRole("button", { name: "Archive" }));
  await screen.findByRole("button", { name: "Reopen" });
  fireEvent.click(screen.getByRole("button", { name: "Reopen" }));
  await screen.findByRole("textbox", { name: "Your message" });
  expect((await topic("project-direction")).messages).toHaveLength(2);
  expect(screen.queryByRole("link", { name: "Compare proofs" })).toBeNull();
  expect(screen.queryByRole("link", { name: "Decisions" })).toBeNull();
});
test("deleting a brainstorm removes it from storage and returns to the list", async () => {
  opened("/brainstorming/project-direction");
  fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
  expect((await topics()).items.some((t) => t.id === "project-direction")).toBe(
    true,
  );
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(
    screen.queryByRole("button", { name: "Delete permanently" }),
  ).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete permanently" }));
  await screen.findByRole("complementary", { name:"Brainstorms" });
  expect((await topics()).items.some((t) => t.id === "project-direction")).toBe(
    false,
  );
});
test("brainstorm pagination requests one filtered page at a time", async () => {
  start();
  const { startBrainstorm } = await import("../api/topics");
  // The default page size is 20; two fixture topics plus 19 new ones spill
  // one item onto a second page.
  for (let i = 0; i < 19; i++) await startBrainstorm(`Idea ${i}`);
  opened("/brainstorming");
  await waitFor(() =>
    expect(document.querySelectorAll(".topic-row")).toHaveLength(20),
  );
  fireEvent.click(screen.getByRole("button", { name: "Next" }));
  await waitFor(() =>
    expect(
      (screen.getByRole("button", { name: "Previous" }) as HTMLButtonElement)
        .disabled,
    ).toBe(false),
  );
  await waitFor(() =>
    expect(document.querySelectorAll(".topic-row")).toHaveLength(1),
  );
  fireEvent.change(
    screen.getByRole("combobox", { name: "Filter" }),
    { target: { value: "Idea 10" } },
  );
  fireEvent.submit(screen.getByRole("combobox",{name:"Filter"}).closest("form")!);
  await waitFor(() =>
    expect(document.querySelectorAll(".topic-row")).toHaveLength(1),
  );
  expect(
    (screen.getByRole("button", { name: "Previous" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
});

test("readers are not offered brainstorm creation, archive or delete controls", async () => {
  start();
  allows("topics.list", "topics.get", "topics.comments.list");
  opened("/brainstorming/project-direction");
  await screen.findByRole("heading", {
    name: "What should ordos-board help us decide?",
  });
  expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Archive" })).toBeNull();
  expect(
    screen.queryByRole("textbox", { name: "Start a brainstorm" }),
  ).toBeNull();
});

test("older comments remain accessible in a long discussion", async () => {
  start();
  for (let index = 0; index < 52; index++) {
    await replyToTopic("project-direction", `Discussion message ${index}`, []);
  }
  opened("/brainstorming/project-direction");
  const messages = within(await screen.findByRole("log", { name: "Discussion messages" }));
  await messages.findByText("Discussion message 51");
  expect(messages.queryByText("Discussion message 0")).toBeNull();
  fireEvent.click(
    screen.getByRole("button", { name: "Load earlier messages" }),
  );
  await messages.findByText("Discussion message 0");
  expect(messages.getByText("Discussion message 51")).toBeDefined();
  expect(
    screen.queryByRole("button", { name: "Load earlier messages" }),
  ).toBeNull();
});
