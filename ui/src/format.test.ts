import { expect, test, vi } from "vitest";
import {
  formatTime,
  formatDuration,
  formatBytes,
  formatRelativeDate,
  formatRelativeTime,
} from "./format";

// A column of durations is read down, so each is written in the one unit that
// makes the column about the order rather than about the durations.
test("a duration is written the way a person says it", () => {
  expect(formatDuration(48), "under a minute").toBe("48s");
  expect(
    formatDuration(700),
    "under an hour, the seconds padded so a column lines up",
  ).toBe("11m 40s");
  expect(formatDuration(18240), "under two days").toBe("5h 04m");
  expect(formatDuration(4 * 86400 + 3600), "beyond that").toBe("4d 01h");
});

// The lists write how long ago in one unit; the roadmap, read a line at a time,
// writes it in words.
test("how long ago is written one way in a column and another in a line", () => {
  const at = (seconds: number) =>
    new Date(Date.now() - seconds * 1000).toISOString();
  expect(formatRelativeTime(at(48))).toBe("48s ago");
  expect(formatRelativeTime(at(700))).toBe("11m ago");
  expect(formatRelativeTime(at(5 * 3600))).toBe("5h ago");
  expect(formatRelativeDate(at(700))).toBe("11 minutes ago");
  expect(formatRelativeDate(at(3600))).toBe("1 hour ago");
  expect(formatRelativeDate(at(30 * 3600))).toBe("yesterday");
  expect(formatRelativeDate(at(3 * 86400))).toBe("3 days ago");
});

// A wait a person is asked to end says both how long it has been and when it
// started, because the two answer different questions.
test("a moment names the day where it was not today", () => {
  const today = new Date();
  today.setHours(18, 12, 0, 0);
  expect(formatTime(today.toISOString()), "today").toBe("18:12");
  const before = new Date(today.getTime() - 86400000);
  expect(formatTime(before.toISOString()), "yesterday").toBe("yesterday 18:12");
  const older = new Date(today.getTime() - 5 * 86400000);
  expect(formatTime(older.toISOString()), "older than that").toMatch(
    /^\d+ \w{3} · 18:12$/,
  );
});

// What a person is reading is whether the file is the one they meant to attach,
// not its exact size.
test("a file's size is written at the precision a person reads it at", () => {
  expect(formatBytes(900)).toBe("900 b");
  expect(formatBytes(4096)).toBe("4 kb");
  expect(formatBytes(188416)).toBe("184 kb");
  expect(formatBytes(4 * 1024 * 1024)).toBe("4.0 mb");
});

test("yesterday follows calendar dates across a daylight-saving boundary", () => {
  // 8 March 2026 lasts 23 hours in New York.
  const zone = process.env.TZ;
  process.env.TZ = "America/New_York";
  vi.useFakeTimers();
  try {
    expect(new Date(2026, 2, 8).getTimezoneOffset()).toBe(300);
    vi.setSystemTime(new Date(2026, 2, 9, 12));
    expect(formatTime(new Date(2026, 2, 8, 18, 12).toISOString())).toBe(
      "yesterday 18:12",
    );
  } finally {
    vi.useRealTimers();
    if (zone === undefined) delete process.env.TZ;
    else process.env.TZ = zone;
  }
});
