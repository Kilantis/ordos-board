import { afterEach, beforeEach, expect, test } from "vitest";
import { start, stop } from "../testing/server";
import { role, saveRole } from "./configuration";

beforeEach(start);
afterEach(stop);

test("creating and editing roles preserve another administrator's changes", async () => {
  await saveRole("ops", ["runs.get"]);
  const opened = await role("ops");
  await expect(saveRole("ops", [])).rejects.toMatchObject({ status: 412 });
  await saveRole("ops", ["runs.update"], opened.etag);
  await expect(saveRole("ops", [], opened.etag)).rejects.toMatchObject({
    status: 412,
  });
  expect((await role("ops")).permissions).toEqual(["runs.update"]);
});
