import { afterEach, expect, test } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { start } from "../testing/server";

afterEach(() => localStorage.removeItem("ordos-board-side"));

test("collapsed navigation opens section links and returns focus when closed", async () => {
  start();
  opened("/iam/users");
  await screen.findByRole("link", { name: "Roles" });
  fireEvent.click(
    await screen.findByRole("button", { name: "Collapse navigation" }),
  );
  const sections = screen.getByRole("navigation", { name: "Sections" });
  expect(within(sections).getAllByRole("button")).toHaveLength(4);
  expect(within(sections).queryByRole("link", { name: "Users" })).toBeNull();
  const iam = within(sections).getByRole("button", { name: "IAM" });
  fireEvent.click(iam);
  const menu = screen.getByRole("group", { name: "IAM" });
  expect(
    within(menu)
      .getByRole("link", { name: "Users" })
      .getAttribute("aria-current"),
  ).toBe("page");
  fireEvent.keyDown(menu, { key: "Escape" });
  expect(screen.queryByRole("group", { name: "IAM" })).toBeNull();
  expect(document.activeElement).toBe(iam);
  fireEvent.click(iam);
  fireEvent.pointerDown(document.body);
  expect(screen.queryByRole("group", { name: "IAM" })).toBeNull();
  fireEvent.click(iam);
  fireEvent.click(
    within(screen.getByRole("group", { name: "IAM" })).getByRole("link", {
      name: "Roles",
    }),
  );
  await waitFor(() =>
    expect(screen.getByRole("region", { name: "Roles" })).toBeTruthy(),
  );
  expect(screen.queryByRole("group", { name: "IAM" })).toBeNull();
});

test("delivery history is its own breadcrumb destination", async () => {
  opened("/webhooks/deliveries");
  const breadcrumb = within(await screen.findByRole("navigation", { name: "Breadcrumb" }));
  expect(await breadcrumb.findByRole("heading", { name: "Deliveries" })).toBeDefined();
});
