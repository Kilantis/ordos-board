import { expect, test } from "vitest";
import { router } from "./router";

test("every page of the application declares its access", () => {
  const undeclared = Object.values(router.routesById)
    .filter(
      (route) =>
        route.parentRoute?.id === "/framed" &&
        route.options.component !== undefined &&
        route.options.beforeLoad === undefined &&
        route.options.staticData?.access === undefined,
    )
    .map((route) => route.fullPath);
  expect(undeclared).toEqual([]);
});
