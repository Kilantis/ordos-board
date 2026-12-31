import { expect, test } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { respondOnce } from "../testing/server";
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

test("failed sign-out warns that the session may remain active", async () => {
  opened("/");
  fireEvent.click(await screen.findByRole("button", { name: /^Account menu/ }));
  respondOnce("POST", "/auth/logout", 500, {code:"INTERNAL", message:"Unavailable"});
  fireEvent.click(await screen.findByRole("menuitem", { name: "Sign out" }));
  await screen.findByText(/session may still be active/);
  expect(screen.queryByRole("button", { name: "Sign in" })).toBeNull();
});
