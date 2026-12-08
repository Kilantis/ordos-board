import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { MarkdownText } from "./markdown";

afterEach(cleanup);

test("formats discussion text without loading remote images or enabling unsafe links", () => {
  const { container } = render(
    <MarkdownText>
      {
        "**Decision**\n\n1. Read [reference](https://example.com/docs).\n2. Keep `config.yaml`.\n\n![diagram](https://example.com/tracker.png)\n\n[unsafe](javascript:alert%281%29)\n\n<script>alert('bad')</script>"
      }
    </MarkdownText>,
  );
  expect(container.querySelector("strong")?.textContent).toBe("Decision");
  expect(container.querySelectorAll("li")).toHaveLength(2);
  expect(
    screen.getByRole("link", { name: "reference" }).getAttribute("rel"),
  ).toContain("noopener");
  expect(screen.getByRole("link", { name: "diagram" })).toBeDefined();
  expect(screen.queryByRole("link", { name: "unsafe" })).toBeNull();
  expect(container.querySelector("img, script")).toBeNull();
});
