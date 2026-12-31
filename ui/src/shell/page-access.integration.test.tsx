import { expect, test, vi } from "vitest";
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
  expect(sidebar.queryByRole("link", { name: "Roles" })).toBeNull();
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

test.each(["/intents/ORD-44?tab=proof", "/runs/ORD-44"])(
  "%s only reads the intent when no related resources are allowed",
  async (path) => {
    start();
    allows("intents.get");
    const requests = vi.fn(fetch);
    vi.stubGlobal("fetch", requests);
    opened(path);
    await screen.findByText("The hooks face");
    const paths = requests.mock.calls.map(([url]) => String(url).split("?")[0]);
    expect(
      paths.some((url) => /\/(dependencies|comments|proof|process)$/.test(url)),
    ).toBe(false);
    expect(screen.queryByRole("tab", { name: "Proof" })).toBeNull();
    expect(screen.queryByRole("log")).toBeNull();
  },
);

test("a topic can be read without listing topics or reading comments", async () => {
  start();
  allows("topics.get");
  const requests = vi.fn(fetch);
  vi.stubGlobal("fetch", requests);
  opened("/brainstorming/project-direction");
  await screen.findByRole("heading", {
    name: /What should ordos-board help us decide/,
  });
  expect(
    requests.mock.calls.some(([url]) =>
      /\/(topics|comments)(\?|$)/.test(String(url)),
    ),
  ).toBe(false);
  expect(screen.queryByRole("log")).toBeNull();
});

test("the kanban needs the process to build its columns", async () => {
  start();
  allows("intents.list");
  opened("/intents");
  expect((await screen.findByRole("alert")).textContent).toContain(
    "permission",
  );
});

test("the runs list needs access to its intent details", async () => {
  start();
  allows("runs.list");
  const requests = vi.fn(fetch);
  vi.stubGlobal("fetch", requests);
  opened("/runs");
  await screen.findByText("You do not have permission to view this page.");
  expect(requests.mock.calls.some(([url]) => String(url).includes("/api/v1/runs"))).toBe(false);
});
