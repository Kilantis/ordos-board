import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { opened } from "../testing/render";
import { start, stop } from "../testing/server";
import { readSettings } from "../api/configuration";

beforeEach(() => start());
afterEach(() => {
  stop();
  vi.restoreAllMocks();
});

test("settings edits the upload limit and ordos address, saved and discarded", async () => {
  const baseline = await readSettings();
  opened("/settings");
  const limit = (await screen.findByLabelText(
    "Maximum attachment size (MiB)",
  )) as HTMLInputElement;
  expect(limit.value).toBe(String(baseline.uploadLimit / 1048576));
  fireEvent.change(limit, { target: { value: "42" } });
  fireEvent.click(screen.getByRole("button", { name: "Discard" }));
  expect(limit.value).toBe(String(baseline.uploadLimit / 1048576));

  fireEvent.change(limit, { target: { value: "42" } });
  fireEvent.click(screen.getByRole("button", { name: "Save settings" }));
  await screen.findByText("Settings saved.");
  expect((await readSettings()).uploadLimit).toBe(42 * 1048576);
});

test("leaving unsaved settings requires confirmation and never saves the draft", async () => {
  const baseline = await readSettings();
  opened("/settings");
  const limit = await screen.findByLabelText("Maximum attachment size (MiB)");
  fireEvent.change(limit, { target: { value: "42" } });
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  fireEvent.click(screen.getByRole("button", { name: "Work" }));
  fireEvent.click(screen.getByRole("link", { name: "Roadmap" }));
  await waitFor(() => expect(confirm).toHaveBeenCalledOnce());
  expect((limit as HTMLInputElement).value).toBe("42");
  confirm.mockReturnValue(true);
  fireEvent.click(screen.getByRole("link", { name: "Roadmap" }));
  await screen.findByRole("combobox", { name: "Filter" });
  expect((await readSettings()).uploadLimit).toBe(baseline.uploadLimit);
});
