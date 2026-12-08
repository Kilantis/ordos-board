import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { opened } from "../testing/render";
import { start, stop } from "../testing/server";
import { signingKey } from "../api/configuration";

beforeEach(() => start());
afterEach(() => {
  stop();
  vi.restoreAllMocks();
});

test("the signing key shows its account read-only, and rotate reuses it", async () => {
  vi.spyOn(window, "confirm").mockReturnValue(true);
  const before = await signingKey();
  opened("/signing-key");
  await screen.findByText(
    `Account: ${before.account} · Key ID: ${before.keyId}`,
  );
  expect(screen.queryByRole("textbox", { name: /account/i })).toBeNull();

  fireEvent.click(screen.getByRole("button", { name: "Rotate key" }));
  await screen.findByText(/Signing key rotated/);
  const after = await signingKey();
  expect(after.account).toBe(before.account);
  expect(after.keyId).not.toBe(before.keyId);
  expect(after.publicKey).not.toBe(before.publicKey);
});
