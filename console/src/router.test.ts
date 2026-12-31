import { expect, test } from "bun:test";
import { createAppRouter } from "#/router.ts";

test("the route tree holds the home route", () => {
  const router = createAppRouter();
  expect(Object.keys(router.routesByPath)).toContain("/");
});
