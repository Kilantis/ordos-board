import { expect, test } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import { respondOnce, start } from "../testing/server";
import { opened } from "../testing/render";

test("Login only offers OIDC outside the application layout", async () => {
  start();
  respondOnce("GET", "/auth/oidc", 200, { enabled: true });
  opened("/sign-in");
  const button = await screen.findByRole<HTMLButtonElement>("button", { name: "Login" });
  await waitFor(() => expect(button.disabled).toBe(false));
  expect(button.form?.getAttribute("action")).toBe("/api/v1/auth/oidc/start");
  expect(button.form?.method).toBe("get");
  expect(button.form?.querySelector("input:not([type=hidden])")).toBeNull();
  expect(screen.queryByRole("navigation")).toBeNull();
  expect(screen.getByText("ordos-board")).toBeDefined();
});

test("a server without OIDC disables Login", async () => {
  opened("/sign-in");
  expect((await screen.findByRole("alert")).textContent).toContain("unavailable");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Login" }).disabled).toBe(true);
  expect(screen.queryByLabelText("Password")).toBeNull();
});
