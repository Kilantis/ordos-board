import { expect, onTestFinished, test, vi } from "vitest";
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

test("the account menu shows and copies the board build for bug reports", async () => {
  vi.stubEnv("PROD", true);
  vi.stubEnv("VITE_BUILD_VERSION", "abc1234-dirty");
  vi.stubEnv("VITE_BUILD_TIME", "2026-01-02T03:04:05.000Z");
  const writeText = vi.fn().mockResolvedValue(undefined);
  const previous = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  onTestFinished(() => {
    vi.unstubAllEnvs();
    if (previous) Object.defineProperty(navigator, "clipboard", previous);
    else Reflect.deleteProperty(navigator, "clipboard");
  });
  opened("/");
  fireEvent.click(await screen.findByRole("button", { name: /^Account menu/ }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "About ordos-board" }));
  const dialog = within(await screen.findByRole("dialog", { name: "About ordos-board" }));
  expect(dialog.getByText("abc1234-dirty")).toBeTruthy();
  expect(dialog.getByText("2026-01-02 03:04:05.000 UTC")).toBeTruthy();
  fireEvent.click(dialog.getByRole("button", { name: "Copy build information" }));
  await dialog.findByText("Build information copied.");
  expect(writeText).toHaveBeenCalledWith(
    "ordos-board UI abc1234-dirty\nBuilt at 2026-01-02T03:04:05.000Z",
  );
  fireEvent.click(dialog.getByRole("button", { name: "Close" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});
