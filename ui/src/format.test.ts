import { expect, test, vi } from "vitest";
import {
  formatTime,
  formatDuration,
  formatBytes,
  formatRelativeDate,
  formatRelativeTime,
} from "./format";

test("durations use at most two units and pad the second unit", () => {
  expect(formatDuration(48), "under a minute").toBe("48s");
  expect(
    formatDuration(700),
    "under an hour, the seconds padded so a column lines up",
  ).toBe("11m 40s");
  expect(formatDuration(18240), "under two days").toBe("5h 04m");
  expect(formatDuration(4 * 86400 + 3600), "beyond that").toBe("4d 01h");
});

test("relative times use abbreviations in columns and full words in dates", () => {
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

test("local times include the day for earlier dates", () => {
  const today = new Date();
  today.setHours(18, 12, 0, 0);
  expect(formatTime(today.toISOString()), "today").toBe("18:12");
  const before = new Date(today);
  before.setDate(today.getDate() - 1);
  expect(formatTime(before.toISOString()), "yesterday").toBe("yesterday 18:12");
  const older = new Date(today);
  older.setDate(today.getDate() - 5);
  expect(formatTime(older.toISOString()), "older than that").toMatch(
    /^\d+ \w{3} · 18:12$/,
  );
});

test("attachment sizes use rounded bytes and kilobytes or one decimal place for megabytes", () => {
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
