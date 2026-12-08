import { expect, test } from "vitest";
import type { ProcessDefinition } from "./api/api";
import { allStates, stateName } from "./process";

const declared: ProcessDefinition = {
  updatedAt: "2026-09-08T00:00:00.000Z",
  version: 3,
  stages: [
    { key: "proposed", name: "proposed", note: "a", outside: false },
    { key: "review", name: "review", note: "b", outside: false },
    { key: "approved", name: "approved", note: "c", outside: false },
  ],
  exceptionStates: [{ key: "deferred", name: "deferred", note: "d", outside: true }],
};

test("every configured state is available, sequence then outside", () => {
  expect(allStates(declared).map((one) => one.key)).toEqual([
    "proposed",
    "review",
    "approved",
    "deferred",
  ]);
});

test("an unconfigured state keeps its key", () => {
  expect(stateName(declared, "unknown")).toBe("unknown");
});

test("renaming preserves the state key", () => {
  const renamed: ProcessDefinition = {
    ...declared,
    stages: declared.stages.map((one) =>
      one.key === "review" ? { ...one, name: "In review" } : one,
    ),
  };
  expect(stateName(renamed, "review")).toBe("In review");
});
