import { expect, test } from "vitest";
import { screen, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { allows, start, stop } from "../testing/server";

test("overview lists what is waiting on the reader as a flat list", async () => {
  opened("/");

  expect(
    (
      await within(
        await screen.findByRole("navigation", { name: "Breadcrumb" }),
      ).findByText("Overview")
    ).closest('[aria-current="page"]'),
    "the page",
  ).not.toBeNull();
  const section = (
    await screen.findByText("Unread activity", {
      selector: ".grp__t",
    })
  ).closest("section")!;
  expect(
    within(section).getAllByRole("link").length,
    "each notification with an intent is a link",
  ).toBeGreaterThan(0);
});

test("overview lists recent intents alongside unread activity", async () => {
  opened("/");

  expect(
    await screen.findByText("Recently updated intents"),
    "the heading",
  ).toBeDefined();
  expect(screen.getByText("View all"), "what the group means").toBeDefined();
  expect(
    screen.getAllByText("The hooks face").length,
    "an intent nobody is holding",
  ).toBeGreaterThan(0);
});

test("overview omits the oldest-wait banner", async () => {
  opened("/");
  await screen.findByText("Recently updated intents");
  expect(screen.queryByText(/the oldest has waited/)).toBeNull();
});

test("the former overview opens the shared home with server-provided ordering", async () => {
  opened("/overview");
  await screen.findByText("Recently updated intents");
  expect(screen.queryByRole("searchbox")).toBeNull();
  expect(
    screen.queryByRole("combobox", { name: "Sort within groups" }),
  ).toBeNull();
  expect(screen.queryByRole("link", { name: "To answer" })).toBeNull();
});

test("overview leaves out unread activity when notifications may not be read", async () => {
  start();
  allows("intents.list");
  opened("/");
  await screen.findByText("Recently updated intents");
  expect(screen.queryByText("Unread activity")).toBeNull();
  expect(screen.queryByText("No unread notifications.")).toBeNull();
  stop();
});
