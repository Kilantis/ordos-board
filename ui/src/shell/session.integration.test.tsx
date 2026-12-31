import { expect, test, vi } from "vitest";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { opened } from "../testing/render";
import { renewals, respondOnce, sessionEndsIn, start } from "../testing/server";
import { queryClient } from "./queries";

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

test("only a refusal ends the session, any other failure keeps the page", async () => {
  start();
  opened("/intents/ORD-44");
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Title" }), {
    target: { value: "Local work" },
  });
  const poll = async () => {
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["session"] });
    });
  };

  respondOnce("GET", "/auth/me", 502, "bad gateway");
  await poll();
  expect(
    screen.getByRole<HTMLInputElement>("textbox", { name: "Title" }).value,
  ).toBe("Local work");

  respondOnce("GET", "/auth/me", 403, {
    code: "FORBIDDEN",
    message: "invalid or expired credentials",
  });
  await poll();
  expect(await screen.findByRole("button", { name: "Sign in" })).toBeDefined();
});
