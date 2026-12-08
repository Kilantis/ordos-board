import { start } from "../testing/server";
import { files } from "../testing/board";
import { expect, test } from "vitest";
import { fireEvent, screen, within } from "@testing-library/react";
import { opened } from "../testing/render";

test("sections follow document order and scenarios stay under their entry channel", async () => {
  opened("/proofs/ORD-42");
  await screen.findByRole("heading", { name: "API scenarios" });
  expect(screen.queryByRole("heading", { name: "UI scenarios" })).toBeNull();
  const section = screen
    .getByRole("heading", { name: "API scenarios" })
    .closest("details")!;
  expect(within(section).getAllByText("sql").length).toBeGreaterThan(0);
  expect(within(section).getAllByText("ui").length).toBeGreaterThan(0);
  expect(
    screen.getByRole("heading", { name: "An extension section" }),
  ).toBeDefined();
  expect(screen.getByText(/"latency"/)).toBeDefined();
  const titles = Array.from(document.querySelectorAll(".doc h2")).map(
    (el) => el.textContent,
  );
  expect(titles.indexOf("API scenarios")).toBeLessThan(
    titles.indexOf("Database changes"),
  );
  expect(screen.queryByText("main 4c81e0")).toBeNull();
});

test("unfold opens all steps including mixed scenarios", async () => {
  opened("/proofs/ORD-42");
  fireEvent.click(await screen.findByRole("button", { name: "Unfold all" }));
  expect(
    Array.from(document.querySelectorAll(".doc details")).every(
      (el) => (el as HTMLDetailsElement).open,
    ),
  ).toBe(true);
});

test("interrupted scenarios are not presented as passed", async () => {
  opened("/proofs/ORD-31");
  await screen.findByRole("heading", { name: "CLI scenarios" });
  expect(screen.getAllByText("interrupted").length).toBeGreaterThan(0);
  expect(screen.queryByText("passed")).toBeNull();
});

test("a missing proof has a readable refusal", async () => {
  opened("/proofs/ORD-44");
  expect(await screen.findByText("No proof recorded yet.")).toBeDefined();
});

test("previously accepted malformed display values remain readable", async () => {
  start();
  const sections = files["ORD-42"].sections;
  const scenario = sections[1].scenarios![0];
  Object.assign(sections[0], { body: { legacyBody: true } });
  Object.assign(scenario, {
    test: { legacyTest: true },
    criteria: "legacy criterion",
  });
  (sections[2].data as Record<string, unknown>[])[0].reason = {
    legacyReason: true,
  };
  opened("/proofs/ORD-42");
  fireEvent.click(await screen.findByRole("button", { name: "Unfold all" }));
  expect(screen.getByText(/"legacyBody": true/)).toBeDefined();
  expect(screen.getByText(/"legacyTest": true/)).toBeDefined();
  expect(screen.getByText("legacy criterion")).toBeDefined();
  expect(screen.getByText(/"legacyReason": true/)).toBeDefined();
});

test("disclosures retain the title, result and arrow slots used by responsive styles", async () => {
  opened("/proofs/ORD-42");
  fireEvent.click(await screen.findByRole("button", { name: "Unfold all" }));
  for (const summary of document.querySelectorAll(".stp > summary")) {
    expect(summary.querySelector(":scope > .stp__x")?.textContent).toBeTruthy();
    expect(summary.querySelector(":scope > .arrow")).not.toBeNull();
  }
  const step = screen.getByText("Create the item").closest("summary")!;
  expect(step.querySelector(":scope > .verd")?.textContent).toBe("passed");
  const scenarios = document.querySelectorAll(".proof-scenario > summary");
  expect(scenarios.length).toBeGreaterThan(0);
  for (const summary of scenarios) {
    expect(summary.querySelector(":scope > .r__t")?.textContent).toBeTruthy();
    expect(summary.querySelector(".r__r > .arrow")).not.toBeNull();
  }
});
