import { expect, test } from "vitest";
import { errorMessage } from "./errors";

test("unknown error codes do not call prototype methods or expose diagnostics", () => {
  for (const code of ["NEW_CODE", "constructor", "toString", "__proto__"]) {
    expect(errorMessage({ code, message: "private backend diagnostic" })).toBe(
      "The request failed. Please try again.",
    );
  }
});
