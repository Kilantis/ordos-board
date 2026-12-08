import { expect, test } from "vitest";
import { roleLabel, rolesLabel } from "./iam";

test("custom role names cannot resolve to Object prototype properties", () => {
  for (const role of ["constructor", "toString", "__proto__"]) {
    expect(roleLabel(role)).toBe(role);
    expect(rolesLabel([role, "reader"])).toBe(`${role}, Reader`);
  }
});
