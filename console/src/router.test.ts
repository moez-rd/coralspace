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
  expect(matches("/platform/projects")).toContain("/_app");
  expect(matches("/p/sales/settings")).toContain("/_app");
});

test("a catalog may be called new, beside the page that creates one", () => {
  expect(matches("/p/sales/catalogs/new").at(-1)).toBe("/_app/p/$project/catalogs/$catalog/");
  expect(matches("/p/sales/catalogs/new-catalog").at(-1)).toBe("/_app/p/$project/catalogs/new-catalog");
});

test("every page of a project is inside the part that only its members see", () => {
  const pages = [
    "",
    "/access/members",
    "/access/service-accounts",
    "/access/grants",
    "/catalogs/lake",
    "/catalogs/lake/raw",
    "/settings",
  ];
  for (const page of pages) {
    expect(matches(`/p/sales${page}`)).toContain("/_app/p/$project");
  }
});
