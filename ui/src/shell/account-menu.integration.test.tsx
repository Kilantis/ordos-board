import { expect, test } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { respondOnce } from "../testing/server";
import { queryClient } from "./queries";

test("a signed-in user changes their own password from the top bar", async () => {
  opened("/");
  fireEvent.click(await screen.findByRole("button", { name: /^Account menu/ }));
  fireEvent.click(
    await screen.findByRole("menuitem", { name: "Change password" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "Change password" }),
  );
  fireEvent.change(dialog.getByLabelText("Current password"), {
    target: { value: "the current password" },
  });
  fireEvent.change(dialog.getByLabelText("New password"), {
    target: { value: "a new password" },
  });
  fireEvent.change(dialog.getByLabelText("Confirm password"), {
    target: { value: "a new password" },
  });
  queryClient.setQueryData(["private-draft"], { title: "Private draft" });
  // The Go handler revokes the current session when the password changes.
  respondOnce("GET", "/auth/me", 403, {
    code: "FORBIDDEN",
    message: "invalid or expired credentials",
  });
  fireEvent.click(dialog.getByRole("button", { name: "Change password" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(await screen.findByRole("button", { name: "Sign in" })).toBeDefined();
  expect(queryClient.getQueryData(["private-draft"])).toBeUndefined();
  expect(queryClient.getQueryData<{ ok: boolean }>(["session"])?.ok).not.toBe(true);
});

test("a refused password change keeps the drawer open with an error", async () => {
  opened("/");
  fireEvent.click(await screen.findByRole("button", { name: /^Account menu/ }));
  fireEvent.click(
    await screen.findByRole("menuitem", { name: "Change password" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "Change password" }),
  );
  respondOnce("PUT", "/auth/password", 403, {
    code: "FORBIDDEN",
    message: "the current password is wrong",
  });
  fireEvent.change(dialog.getByLabelText("Current password"), {
    target: { value: "wrong password" },
  });
  fireEvent.change(dialog.getByLabelText("New password"), {
    target: { value: "a new password" },
  });
  fireEvent.change(dialog.getByLabelText("Confirm password"), {
    target: { value: "a new password" },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Change password" }));
  await dialog.findByText("Access denied. Check your sign-in details.");
  expect(screen.getByRole("dialog"), "the drawer stays open").toBeDefined();
  expect(
    (dialog.getByLabelText("Current password") as HTMLInputElement).value,
    "the entered value is retained",
  ).toBe("wrong password");
});

test("signing out of a session that already ended leaves the application", async () => {
  opened("/");
  fireEvent.click(await screen.findByRole("button", { name: /^Account menu/ }));
  const ended = {
    code: "FORBIDDEN",
    message: "invalid or expired credentials",
  };
  respondOnce("POST", "/auth/logout", 403, ended);
  respondOnce("GET", "/auth/me", 403, ended);
  fireEvent.click(await screen.findByRole("menuitem", { name: "Sign out" }));
  expect(await screen.findByRole("button", { name: "Sign in" })).toBeDefined();
});
