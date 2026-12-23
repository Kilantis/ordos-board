import { expect, test } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { respondOnce, start } from "../testing/server";
import { opened } from "../testing/render";

test("sign-in is outside the application layout", async () => {
  opened("/sign-in");

  expect(
    await screen.findByRole("button", { name: "Sign in" }),
    "the way in",
  ).toBeDefined();
  expect(screen.queryByRole("navigation"), "the navigation").toBeNull();
  expect(screen.getByText("ordos-board")).toBeDefined();
});

test("sign-in without a password displays an error", async () => {
  opened("/sign-in");

  fireEvent.click(await screen.findByRole("button", { name: "Sign in" }));
  expect(
    await screen.findByText("Access denied. Check your sign-in details."),
    "what the board says",
  ).toBeDefined();
});

test("a login need not be an email and is displayed after signing in", async () => {
  opened("/sign-in");
  fireEvent.change(await screen.findByRole("textbox", { name: "Login" }), {
    target: { value: "admin" },
  });
  fireEvent.change(screen.getByLabelText("Password"), {
    target: { value: "a valid password" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
  fireEvent.click(await screen.findByRole("button", { name: /^Account menu/ }));
  await screen.findByRole("menuitem", { name: "Sign out" });
  expect(
    screen.getByRole("button", { name: "Account menu: tester@example.invalid" }),
  ).toBeDefined();
});

test("OpenID Connect keeps local sign-in available", async () => {
  start();
  respondOnce("GET", "/auth/oidc", 200, { enabled: true });
  opened("/sign-in");
  expect(await screen.findByRole("button", { name: /OpenID Connect/ })).toBeDefined();
  expect(screen.getByRole("button", { name: "Sign in" })).toBeDefined();
});
