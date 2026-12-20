import { expect, test } from "vitest";
import { fireEvent, screen, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { allows, start } from "../testing/server";

test("navigation offers only the pages whose route may open", async () => {
  start();
  allows("intents.list", "federations.list");
  opened("/roadmap");
  const sidebar = within(
    await screen.findByRole("navigation", { name: "Sections" }),
  );
  await sidebar.findByRole("link", { name: "Roadmap" });
  fireEvent.click(sidebar.getByRole("button", { name: "IAM" }));
  expect(
    sidebar.getByRole("link", { name: "Identity federations" }),
  ).toBeTruthy();
  expect(sidebar.getByRole("link", { name: "Roles" })).toBeTruthy();
  expect(sidebar.queryByRole("link", { name: "Users" })).toBeNull();
  expect(sidebar.queryByRole("link", { name: "Brainstorming" })).toBeNull();
  expect(sidebar.queryByRole("button", { name: "Process" })).toBeNull();
});

test("a page opened by its address without its access shows a refusal", async () => {
  start();
  allows("intents.list");
  opened("/iam/users");
  expect((await screen.findByRole("alert")).textContent).toBe(
    "You do not have permission to view this page.",
  );
  expect(screen.queryByRole("region", { name: "Users" })).toBeNull();
});
