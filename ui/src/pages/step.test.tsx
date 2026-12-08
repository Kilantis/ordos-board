import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { Step } from "./step";

afterEach(cleanup);

test("an expected HTTP refusal remains a passed check", () => {
  render(
    <Step
      step={{
        type: "api",
        title: "Reject an empty name",
        status: "passed",
        data: {
          request: {
            method: "POST",
            url: "/items",
            query: { mode: "strict" },
            model: { oneOf: [{ type: "string" }, { type: "null" }] },
          },
          response: {
            status: 422,
            headers: { "Content-Type": "application/json" },
            body: { field: "name" },
          },
        },
      }}
    />,
  );
  expect(screen.getByText("passed")).toBeDefined();
  expect(screen.queryByText("failed")).toBeNull();
  expect(screen.getAllByText(/oneOf/).length).toBeGreaterThan(0);
  expect(screen.getAllByText(/strict/).length).toBeGreaterThan(0);
});

test("SQL preserves null, numbers and whitespace inside values", () => {
  render(
    <Step
      step={{
        type: "sql",
        title: "Read rows",
        data: {
          query: "select a,b,c",
          columns: ["a", "b", "c"],
          rows: [[null, 42, "two  spaces"]],
        },
      }}
    />,
  );
  expect(screen.getByRole("cell", { name: "null" })).toBeDefined();
  expect(screen.getByRole("cell", { name: "42" })).toBeDefined();
  expect(screen.getByRole("cell", { name: "two spaces" }).textContent).toBe(
    "two  spaces",
  );
});

test("unknown types retain nested recorded data", () => {
  render(
    <Step
      step={{
        type: "queue",
        title: "Inspect a delivery",
        data: { delivery: { retries: 2, body: [1, null] } },
      }}
    />,
  );
  expect(screen.getByText(/"retries": 2/)).toBeDefined();
});

test("media uses same-origin references and never embeds third-party URLs", () => {
  const { container } = render(
    <Step
      step={{
        type: "ui",
        title: "View item",
        data: {
          screenshot: "/api/v1/files/image/content",
          video: "https://elsewhere.test/movie.mp4",
        },
      }}
    />,
  );
  expect(
    screen.getByRole("img", { name: "View item" }).getAttribute("src"),
  ).toContain("/api/v1/files/image/content");
  expect(container.querySelector("video")).toBeNull();
  expect(screen.getByText("https://elsewhere.test/movie.mp4")).toBeDefined();
});
