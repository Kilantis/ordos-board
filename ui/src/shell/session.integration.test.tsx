import { expect, test, vi } from "vitest";
import { act, screen, waitFor } from "@testing-library/react";
import { opened } from "../testing/render";
import { renewals, sessionEndsIn, start } from "../testing/server";

// A session ends after a while. Nobody should be dropped in the middle of
// writing something because of it.
test("a session close to its end is renewed", async () => {
  start();
  sessionEndsIn(0.2);
  opened("/roadmap");
  await screen.findByText("The docker runner");
  await waitFor(() => expect(renewals()).toBeGreaterThan(0));
});

test("a session with hours left is left alone", async () => {
  start();
  sessionEndsIn(11);
  opened("/roadmap");
  await screen.findByText("The docker runner");
  expect(renewals()).toBe(0);
});

test("an open page renews when its session reaches the renewal window", async () => {
  start();
  sessionEndsIn(1 + 5 / 3600);
  opened("/roadmap");
  await screen.findByText("The docker runner");
  vi.useFakeTimers();
  try {
    // The timer was scheduled before fake timers; move the query's expiration
    // forward to schedule it under the controlled clock.
    const { queryClient } = await import("./queries");
    await act(async () => {
      sessionEndsIn(1 + 5 / 3600);
      await queryClient.invalidateQueries({ queryKey: ["session"] });
    });
    expect(renewals()).toBe(0);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(renewals()).toBe(1);
  } finally {
    vi.useRealTimers();
  }
});
