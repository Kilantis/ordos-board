import { afterEach, expect, test, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { opened } from "../testing/render";
import { applyTheme, readTheme } from "./theme";

afterEach(() => {
  vi.restoreAllMocks();
  document.documentElement.removeAttribute("data-theme");
});

test("blocked browser preferences do not prevent rendering or layout changes", async () => {
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw new DOMException("Blocked", "SecurityError");
  });
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("Blocked", "SecurityError");
  });
  opened("/");
  applyTheme(readTheme());
  expect(document.documentElement.dataset.theme).toBe("light");
  fireEvent.click(
    await screen.findByRole("button", { name: "Switch to dark mode" }),
  );
  expect(document.documentElement.dataset.theme).toBe("dark");
  fireEvent.click(screen.getByRole("button", { name: "Collapse navigation" }));
  expect(
    screen.getByRole("button", { name: "Expand navigation" }),
  ).toBeDefined();
});
