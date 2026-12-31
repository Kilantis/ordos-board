import { beforeEach, expect, test, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { allows, start, respondOnce } from "../testing/server";
import {
  comment,
  deleteComment,
  intent,
  roadmap,
  writeIntent,
} from "../api/api";
import { queryClient } from "../shell/queries";
beforeEach(() => {
  HTMLElement.prototype.scrollIntoView = vi.fn();
  localStorage.removeItem("ordos-board-read-v1");
  sessionStorage.clear();
});
test("intent and proof are tabs sharing one comment draft and thread", async () => {
  opened("/intents/ORD-42");
  await screen.findByRole("heading", { name: "The docker runner" });
  const box = screen.getByRole("textbox", { name: "Your message" });
  fireEvent.change(box, { target: { value: "Keep this while reading proof" } });
  fireEvent.click(screen.getByRole("tab", { name: /Proof/ }));
  await screen.findByRole("heading", { name: "API scenarios" });
  expect(
    (
      screen.getByRole("textbox", {
        name: "Your message",
      }) as HTMLTextAreaElement
    ).value,
  ).toBe("Keep this while reading proof");
  fireEvent.click(screen.getByRole("button", { name: "Comment" }));
  await within(screen.getByRole("log")).findByText(
    "Keep this while reading proof",
  );
  // A comment written from the recording joins the work's conversation, and
  // records which recording it was written from.
  const saved = await intent("ORD-42");
  expect(saved.ok && saved.value.conversation.at(-1)?.proof).toBe(
    saved.ok ? saved.value.recording : undefined,
  );
  fireEvent.click(screen.getByRole("tab", { name: "Intent" }));
  await waitFor(() =>
    expect(document.querySelector(".doc__k")?.textContent).toBe("what it is"),
  );
  expect(
    within(screen.getByRole("log")).getByText("Keep this while reading proof"),
  ).toBeDefined();
  expect(screen.queryByRole("button", { name: /Reload/ })).toBeNull();
});
test("marking all comments read clears pending flags without replying", async () => {
  opened("/intents/ORD-43");
  const read = await screen.findByRole("button", { name: "Mark all read" });
  fireEvent.click(read);
  await waitFor(() => expect((read as HTMLButtonElement).disabled).toBe(true));
  const result = await roadmap();
  expect(
    result.ok && result.value.items.find((i) => i.intent === "ORD-43")?.unread,
  ).toBe(0);
  await comment("ORD-43", "My own comment", []);
  await queryClient.invalidateQueries();
  expect(
    (screen.getByRole("button", { name: "Mark all read" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
});
test("status changes offer every configured state", async () => {
  // Exercise the transition control with a restricted permission set.
  start();
  allows(
    "intents.get",
    "intents.transition",
    "process.get",
    "intents.comments.list",
  );
  opened("/intents/ORD-44");
  const select = (await screen.findByRole("combobox", {
    name: "Change status",
  })) as HTMLSelectElement;
  expect(select.textContent).toContain("in code");
  fireEvent.click(select);
  expect(screen.getByRole("option", { name: "parked" })).toBeDefined();
  expect(screen.getByRole("option", { name: "ready to code" })).toBeDefined();
  fireEvent.click(screen.getByRole("option", { name: "parked" }));
  await waitFor(() =>
    expect(
      screen.getByRole("combobox", { name: "Change status" }).textContent,
    ).toContain("parked"),
  );
  const result = await intent("ORD-44");
  expect(result.ok && result.value.state).toBe("parked");
});
test("dependencies show both directions and link directly", async () => {
  opened("/intents/ORD-43");
  await screen.findByText("Depends on");
  fireEvent.click(
    screen.getByRole("link", { name: /ORD-42 · The docker runner/ }),
  );
  await screen.findByRole("heading", { name: "The docker runner" });
  expect(
    screen.getByRole("link", { name: /ORD-38 · The run store/ }),
  ).toBeDefined();
  expect(
    screen.getByRole("link", { name: /ORD-43 · The kubernetes runner/ }),
  ).toBeDefined();
});
test("files can be dropped over the entire comment form", async () => {
  opened("/intents/ORD-44");
  const box = await screen.findByRole("textbox", { name: "Your message" });
  const file = new File(["example"], "example.txt", { type: "text/plain" });
  fireEvent.drop(box, { dataTransfer: { files: [file] } });
  // The file is stored before the message that will refer to it.
  expect(
    await screen.findByRole("button", { name: "Remove example.txt" }),
  ).toBeDefined();
  fireEvent.change(box, { target: { value: "See this example" } });
  fireEvent.click(screen.getByRole("button", { name: "Comment" }));
  await within(screen.getByRole("log")).findByText("See this example");
  expect(
    within(screen.getByRole("log")).getByText("example.txt"),
  ).toBeDefined();
});
test("an unknown intent provides the way back", async () => {
  opened("/intents/ORD-999");
  await screen.findByText(/Intent ORD-999 was not found/i);
  expect(
    screen.getAllByRole("link", { name: "Roadmap" }).length,
  ).toBeGreaterThan(0);
});

test("discussion rail hides comments without discarding the draft", async () => {
  opened("/intents/ORD-42");
  await screen.findByRole("heading", { name: "The docker runner" });
  const header = within(
    document.querySelector(".ds-app__topbar") as HTMLElement,
  );
  expect(header.queryByRole("link", { name: "← Roadmap" })).toBeNull();
  fireEvent.change(screen.getByRole("textbox", { name: "Your message" }), {
    target: { value: "Keep my draft" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Hide discussion" }));
  expect(screen.queryByRole("textbox", { name: "Your message" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Show discussion" }));
  expect(
    (
      screen.getByRole("textbox", {
        name: "Your message",
      }) as HTMLTextAreaElement
    ).value,
  ).toBe("Keep my draft");
  expect(
    screen.queryByRole("navigation", { name: "Intent sections" }),
  ).toBeNull();
  expect(screen.getByRole("heading", { name: "Summary" })).toBeDefined();
  fireEvent.click(screen.getByRole("tab", { name: /Proof/ }));
  // The proof's own content now renders beside its heading, not the top bar.
  expect(
    await screen.findByRole("button", { name: "Unfold all" }),
  ).toBeDefined();
  expect(screen.queryByText("Auto-refresh · 10s")).toBeNull();
});

test("a dependency is recorded and removed from the intent", async () => {
  opened("/intents/ORD-44");
  await screen.findByText("Depends on");
  // The control appears once the board has said this reader may record one.
  fireEvent.click(
    await screen.findByRole("button", { name: "Add dependency" }),
  );
  const comes = await screen.findByRole("textbox", { name: "Comes after" });

  fireEvent.change(comes, { target: { value: "ORD-42" } });
  fireEvent.click(screen.getByRole("button", { name: "Add dependency" }));
  await screen.findByRole("link", { name: /ORD-42 · The docker runner/ });

  const one = await intent("ORD-44");
  expect(one.ok && one.value.dependencies.map((two) => two.intent)).toEqual([
    "ORD-42",
  ]);

  fireEvent.click(
    screen.getByRole("button", { name: "Stop depending on ORD-42" }),
  );
  await waitFor(async () => {
    const after = await intent("ORD-44");
    expect(after.ok && after.value.dependencies).toHaveLength(0);
  });
});

test("a rejected dependency displays the server error", async () => {
  opened("/intents/ORD-44");
  await screen.findByText("Depends on");
  fireEvent.click(
    await screen.findByRole("button", { name: "Add dependency" }),
  );
  const comes = await screen.findByRole("textbox", { name: "Comes after" });
  respondOnce("PATCH", "/intents/ORD-44", 409, {
    code: "CONFLICT",
    message: "this dependency would create a cycle",
  });
  fireEvent.change(comes, { target: { value: "ORD-44" } });
  fireEvent.click(screen.getByRole("button", { name: "Add dependency" }));
  await waitFor(() =>
    expect(
      screen
        .getAllByRole("alert")
        .map((one) => one.textContent)
        .join(" "),
    ).toContain("no longer allowed"),
  );
});

test("an intent's title and multiline description can be rewritten", async () => {
  opened("/intents/ORD-44");
  await screen.findByRole("heading", { name: "The hooks face" });
  const before = await intent("ORD-44");

  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Title" }), {
    target: { value: "The hooks face, renamed" },
  });
  const description = screen.getByRole("textbox", {
    name: "What somebody wants",
  });
  expect(description.tagName).toBe("TEXTAREA");
  fireEvent.change(description, {
    target: { value: "First requirement.\nSecond requirement." },
  });
  fireEvent.change(screen.getByRole("textbox", { name: "Summary" }), {
    target: { value: "Human-authored summary" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));

  await screen.findByRole("heading", { name: "The hooks face, renamed" });
  const after = await intent("ORD-44");
  expect(after.ok && after.value.title).toBe("The hooks face, renamed");
  expect(after.ok && after.value.short).toBe("Human-authored summary");
  expect(after.ok && after.value.document).toEqual(
    before.ok && before.value.document,
  );
  expect(after.ok && after.value.points).toEqual(
    before.ok && before.value.points,
  );
  expect(after.ok && after.value.facts).toEqual(
    before.ok && before.value.facts,
  );
  expect(after.ok && after.value.want).toBe(
    "First requirement.\nSecond requirement.",
  );
  expect(
    after.ok && before.ok && after.value.state,
    "rewriting does not move the work",
  ).toBe(before.ok ? before.value.state : "");
});

test("intent sections render paragraphs and Markdown lists", async () => {
  start();
  await writeIntent("ORD-44", {
    title: "The hooks face",
    want: "Readable requirements",
    document: [
      { title: "Behavior", body: "**Confirm** first.\n\n- Keep the current state on cancel.\n- Save on confirmation." },
      { title: "Question", body: "Choose **one** option.\n\nKeep the answer short.", open: true },
    ],
  });
  opened("/intents/ORD-44");
  const text = await screen.findByText("Confirm", { selector: "strong" });
  const section = text.closest(".doc__s")!;
  expect(section.querySelectorAll("li")).toHaveLength(2);
  expect(document.querySelector(".open strong")?.textContent).toBe("one");
  expect(document.querySelectorAll(".open p")).toHaveLength(2);
});

test("an intent can be closed and reopened without losing its content", async () => {
  // Closing and reopening are separate permissions.
  start();
  allows(
    "intents.get",
    "intents.close",
    "intents.open",
    "intents.comments.list",
  );
  opened("/intents/ORD-44");
  await screen.findByRole("heading", { name: "The hooks face" });
  const before = await intent("ORD-44");
  fireEvent.click(await screen.findByRole("button", { name: "Close" }));
  await screen.findByText("Closed intent. Reopen it before editing.");
  const closed = await intent("ORD-44");
  expect(closed.ok && closed.value.closed).toBe(true);
  expect(closed.ok && closed.value.document).toEqual(
    before.ok && before.value.document,
  );
  fireEvent.click(screen.getByRole("button", { name: "Reopen" }));
  await waitFor(() =>
    expect(
      screen.queryByText("Closed intent. Reopen it before editing."),
    ).toBeNull(),
  );
});

test("a reader is offered no way to rewrite or close", async () => {
  start();
  allows("intents.list", "intents.get", "intents.comments.list");
  opened("/intents/ORD-44");
  await screen.findByRole("heading", { name: "The hooks face" });
  expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
  expect(screen.queryByRole("combobox", { name: "Change status" })).toBeNull();
});

test("your own message can be rewritten and taken back", async () => {
  opened("/intents/ORD-43");
  const box = await screen.findByRole("textbox", { name: "Your message" });
  fireEvent.change(box, { target: { value: "Mine to fix" } });
  fireEvent.click(screen.getByRole("button", { name: "Comment" }));
  const log = screen.getByRole("log");
  await within(log).findByText("Mine to fix");

  const edit = within(
    within(log).getByText("Mine to fix").closest("article")!,
  ).getByRole("button", { name: /Edit message/ });
  fireEvent.click(edit);
  fireEvent.change(screen.getByRole("textbox", { name: "Edit this message" }), {
    target: { value: "Mine, fixed" },
  });
  fireEvent.click(within(log).getByRole("button", { name: "Save" }));
  await screen.findByText("Mine, fixed");

  await waitFor(() => {
    const button = within(
      screen.getByText("Mine, fixed").closest("article")!,
    ).getByRole("button", { name: /Delete message/ }) as HTMLButtonElement;
    expect(button.disabled).toBe(false);
    fireEvent.click(button);
  });
  await waitFor(() => expect(screen.queryByText("Mine, fixed")).toBeNull());
});

test("without route permission no comment can be edited", async () => {
  start();
  allows(
    "intents.get",
    "intents.list",
    "intents.comments.list",
    "intents.notifications.list",
    "intents.proof.get",
  );
  opened("/intents/ORD-43");
  const log = await screen.findByRole("log");
  // ORD-43's conversation is what ordos said; none of it is this reader's. The
  // "Mark all read" button is enabled once those messages have arrived.
  await waitFor(() =>
    expect(
      (
        screen.getByRole("button", {
          name: "Mark all read",
        }) as HTMLButtonElement
      ).disabled,
    ).toBe(false),
  );
  expect(
    within(log).queryAllByRole("button", { name: /Edit message/ }),
    "nothing of ordos's is offered for editing",
  ).toHaveLength(0);
});

test("a comment waits for its attachment upload", async () => {
  opened("/intents/ORD-44");
  const box = await screen.findByRole("textbox", { name: "Your message" });
  const fetch = globalThis.fetch;
  let finishUpload!: () => void;
  const pending = new Promise<void>((resolve) => {
    finishUpload = resolve;
  });
  vi.stubGlobal("fetch", async (...args: Parameters<typeof fetch>) => {
    if (String(args[0]).endsWith("/objects")) await pending;
    return fetch(...args);
  });
  fireEvent.change(box, { target: { value: "With an attachment" } });
  fireEvent.drop(box, {
    dataTransfer: { files: [new File(["text"], "upload.txt")] },
  });
  const submit = screen.getByRole("button", {
    name: "Comment",
  }) as HTMLButtonElement;
  expect(submit.disabled).toBe(true);
  finishUpload();
  await screen.findByRole("button", { name: "Remove upload.txt" });
  expect(submit.disabled).toBe(false);
  fireEvent.click(submit);
  await within(screen.getByRole("log")).findByText("With an attachment");
  expect(within(screen.getByRole("log")).getByText("upload.txt")).toBeDefined();
  vi.unstubAllGlobals();
});

// `closed` is now a field on the intent itself, independent of which state
// it sits in; the mock's `/intents/{id}` body is overridden for the once so
// the screen sees a closed intent without the board needing to model one.
function closedIntentBody(): Record<string, unknown> {
  return {
    id: "ORD-44",
    closed: true,
    pending: false,
    position: 0,
    title: "The hooks face",
    want: "",
    state: "in-code",
    written: true,
    comments: 0,
    unread: 0,
    created: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
    moved: new Date().toISOString(),
  };
}

test("closed intent keeps comments but hides editing and requires reopening permission", async () => {
  start();
  respondOnce("GET", "/intents/ORD-44", 200, closedIntentBody());
  allows(
    "intents.get",
    "intents.update",
    "intents.transition",
    "intents.comments.create",
    "intents.comments.list",
  );
  opened("/intents/ORD-44");
  await screen.findByText("Closed intent. Reopen it before editing.");
  expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
  expect(screen.queryByRole("combobox", { name: "Change status" })).toBeNull();
  expect(screen.queryByRole("textbox", { name: "Comes after" })).toBeNull();
  expect(screen.getByRole("textbox", { name: "Your message" })).toBeDefined();
});

test("reopening a closed intent uses the explicit endpoint and reports refusal", async () => {
  start();
  respondOnce("GET", "/intents/ORD-44", 200, closedIntentBody());
  allows("intents.get", "intents.open", "intents.comments.list");
  opened("/intents/ORD-44");
  const reopen = await screen.findByRole("button", { name: "Reopen" });
  respondOnce("POST", "/intents/ORD-44:open", 409, {
    code: "CONFLICT",
    message: "State changed before reopening.",
  });
  fireEvent.click(reopen);
  await screen.findByText(
    "The data has changed or this operation is no longer allowed.",
  );
});

test("a failed dependency read preserves input and enables retry", async () => {
  opened("/intents/ORD-44");
  fireEvent.click(await screen.findByRole("button", { name: "Add dependency" }));
  const input = screen.getByRole("textbox", { name: "Comes after" }) as HTMLInputElement;
  fireEvent.change(input, { target: { value: "ORD-42" } });
  respondOnce("GET", "/intents/ORD-44/dependencies", 503, { code: "UNREACHABLE", message: "temporary failure" });
  fireEvent.click(screen.getByRole("button", { name: "Add dependency" }));
  await screen.findByText("Could not reach the server. Please try again.");
  expect(input.value).toBe("ORD-42");
  expect(input.disabled).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Add dependency" }));
  await screen.findByRole("link", { name: /ORD-42 · The docker runner/ });
});

test("read markers require the notification-list permission", async () => {
  start();
  allows("intents.get", "intents.dependencies.list", "intents.comments.list");
  opened("/intents/ORD-43");
  const button = await screen.findByRole("button", { name: "Mark all read" }) as HTMLButtonElement;
  expect(button.disabled).toBe(true);
});

test("an external close during refresh keeps the unsaved document available", async () => {
  opened("/intents/ORD-44");
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
  const title = screen.getByRole("textbox", { name: "Title" });
  fireEvent.change(title, { target: { value: "Local work" } });
  respondOnce("GET", "/intents/ORD-44", 200, closedIntentBody());
  await queryClient.invalidateQueries({ queryKey: ["intent", "ORD-44"] });
  await screen.findByText("Closed intent. Reopen it before editing.");
  expect((screen.getByRole("textbox", { name: "Title" }) as HTMLInputElement).value).toBe("Local work");
  expect((screen.getByRole("button", {name: "Save"}) as HTMLButtonElement).disabled).toBe(true);
});

test("switching accounts does not expose a previous comment draft", async () => {
  opened("/intents/ORD-44");
  const box = await screen.findByRole("textbox", { name: "Your message" });
  fireEvent.change(box, {target: {value:"Private note"}});
  respondOnce("GET", "/auth/me", 200, {
    account: {id:"second", name:"Second", kind:"user", roles:[]},
    permissions:["intents.get", "intents.comments.create", "intents.comments.list"],
    csrf:"second", expires:new Date(Date.now()+7200000).toISOString(),
  });
  await queryClient.invalidateQueries({queryKey:["session"]});
  await screen.findByRole("button", {name: "Account menu: second"});
  await waitFor(() => expect((screen.getByRole("textbox",{name:"Your message"}) as HTMLTextAreaElement).value).toBe(""));
});

test("an edit of a replaced version is refused and keeps the draft", async () => {
  opened("/intents/ORD-44");
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
  const title = screen.getByRole<HTMLInputElement>("textbox", { name: "Title" });
  fireEvent.change(title, { target: { value: "Local work" } });
  await writeIntent("ORD-44", { title: "Written elsewhere", want: "Other" });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText(/The intent changed. Copy your edits/);
  expect(title.value).toBe("Local work");
  const kept = await intent("ORD-44");
  expect(kept.ok && kept.value.title).toBe("Written elsewhere");
});

test("unresolved questions include their options and recorded data", async () => {
  start();
  respondOnce("GET", "/intents/ORD-44", 200, {
    ...closedIntentBody(), document: [{open:true,title:"Question",items:["First option"],data:{ref:"recorded"}}],
  });
  opened("/intents/ORD-44");
  await screen.findByText("Question");
  expect(screen.getByText("First option")).toBeDefined();
  expect(screen.getByText(/"ref": "recorded"/)).toBeDefined();
});

test("a message deleted elsewhere while it is edited gives the actions back", async () => {
  start();
  opened("/intents/ORD-42");
  const edits = await screen.findAllByRole("button", {
    name: /^Edit message of/,
  });
  expect(edits.length).toBeGreaterThan(1);
  fireEvent.click(edits.at(-1)!);
  const editor = await screen.findByRole<HTMLTextAreaElement>("textbox", {
    name: "Edit this message",
  });
  const about = { about: "intents", id: "ORD-42" } as const;
  const listed = await fetch("/api/v1/intents/ORD-42/comments");
  const { items } = (await listed.json()) as {
    items: { id: string; text: string }[];
  };
  const edited = items.find((one) => one.text === editor.value)!;
  expect((await deleteComment(about, edited.id)).ok).toBe(true);
  await queryClient.invalidateQueries();
  await waitFor(() =>
    expect(
      screen.queryByRole("textbox", { name: "Edit this message" }),
    ).toBeNull(),
  );
  expect(
    screen.getAllByRole("button", { name: /^Edit message of/ }).length,
  ).toBe(edits.length - 1);
});
