import { expect, test } from "vitest";
import { fireEvent, screen, within } from "@testing-library/react";
import { opened } from "../testing/render";

test("old proof-list links lead to unread work on the roadmap", async () => {
  opened("/proofs");
  await screen.findByText("The docker runner");
  expect(
    within(screen.getByRole("navigation", { name: "Breadcrumb" })).getByRole(
      "heading",
      { name: "Roadmap" },
    ),
  ).toBeDefined();
  expect(screen.queryByRole("link", { name: "Proofs" })).toBeNull();
  fireEvent.click(screen.getByRole("link", { name: "Open proof ORD-42" }));
  await screen.findByRole("heading", { name: "API scenarios" });
  expect(
    screen.getByRole("tab", { name: /Proof/ }).getAttribute("aria-selected"),
  ).toBe("true");
});

// A proof is now filed once and read as-is: there is no history to browse,
// nothing to archive, and no separate read/unread mark to toggle.
test("a filed proof renders read-only, without any archive or read-tracking control", async () => {
  opened("/intents/ORD-42?tab=proof");
  await screen.findByRole("heading", { name: "API scenarios" });
  expect(
    screen.queryByRole("button", { name: /Archive recording/ }),
  ).toBeNull();
  expect(screen.queryByRole("button", { name: /Mark proof as/ })).toBeNull();
  expect(screen.queryByRole("button", { name: "Recordings" })).toBeNull();
  expect(
    await screen.findByRole("button", { name: "Unfold all" }),
  ).toBeDefined();
});
