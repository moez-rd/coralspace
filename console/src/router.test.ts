import { expect, test } from "bun:test";
import { createAppRouter } from "#/router.ts";

const matches = (path: string) =>
  createAppRouter()
    .matchRoutes(path, {})
    .map((match) => match.routeId as string);

test("only the Sign in page is open to a visitor who is not signed in", () => {
  expect(matches("/sign-in")).not.toContain("/_app");
  expect(matches("/")).toContain("/_app");
  expect(matches("/no/such/page")).toContain("/_app");
});
