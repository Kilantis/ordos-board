import { afterEach, beforeEach, test, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { opened } from "../testing/render";
import { start, stop, respondOnce } from "../testing/server";

beforeEach(() => start());
afterEach(() => {
  stop();
  vi.restoreAllMocks();
});

test("failed webhooks can be retried from delivery history", async () => {
  respondOnce("GET", "/webhooks/deliveries", 200, {
    items: [
      {
        id: "delivery-1",
        call: { name: "Code intent", endpoint: "https://ordos.example.test/run" },
        state: "failed",
        attempts: 8,
        status: 503,
        created: "2026-09-09T00:00:00Z",
        nextAttempt: "2026-09-09T00:10:00Z",
      },
    ],
  });
  opened("/webhooks/deliveries");
  await screen.findByText("HTTP 503");
  respondOnce("POST", "/webhooks/deliveries/delivery-1:retry", 204, null);
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await screen.findByText("No webhook deliveries.");
});
