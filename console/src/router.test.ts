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

test("a connection has its own page, whatever its name, beside the page that adds one", () => {
  const connections = "/_app/p/$project/connections";
  expect(matches("/p/sales/connections/new").at(-1)).toBe(`${connections}/$connection/`);
  expect(matches("/p/sales/connections/new-connection").at(-1)).toBe(`${connections}/new-connection/`);
  expect(matches("/p/sales/connections/new-connection/git").at(-1)).toBe(`${connections}/new-connection/$kind`);
  expect(matches("/p/sales/connections/shop/edit").at(-1)).toBe(`${connections}/$connection/edit`);
});

test("an ingestion and a transformation have their own pages, whatever their names, beside those that create one", () => {
  for (const kind of ["ingestion", "transformation"]) {
    const pages = `/_app/p/$project/${kind}s`;
    expect(matches(`/p/sales/${kind}s/new`).at(-1)).toBe(`${pages}/$name/`);
    expect(matches(`/p/sales/${kind}s/new/edit`).at(-1)).toBe(`${pages}/$name/edit`);
    expect(matches(`/p/sales/${kind}s/new-${kind}`).at(-1)).toBe(`${pages}/new-${kind}/`);
    expect(matches(`/p/sales/${kind}s/new-${kind}/dlt`).at(-1)).toBe(`${pages}/new-${kind}/$tool`);
  }
});

test("a table may be called as a tab of its page", () => {
  const table = "/_app/p/$project/catalogs/$catalog/$namespace/$table";
  expect(matches("/p/sales/catalogs/lake/raw/access").at(-1)).toBe(`${table}/`);
  expect(matches("/p/sales/catalogs/lake/raw/access/access").at(-1)).toBe(`${table}/access`);
});

test("every page of a project is inside the part that only its members see", () => {
  const pages = [
    "",
    "/access/members",
    "/access/service-accounts",
    "/access/grants",
    "/catalogs/lake",
    "/catalogs/lake/raw",
    "/catalogs/lake/raw/orders",
    "/catalogs/lake/raw/orders/snapshots",
    "/catalogs/lake/raw/orders/preview",
    "/catalogs/lake/raw/orders/access",
    "/sql",
    "/connections",
    "/connections/new-connection",
    "/connections/new-connection/git",
    "/connections/shop",
    "/connections/shop/edit",
    "/ingestions",
    "/ingestions/new-ingestion",
    "/ingestions/new-ingestion/dlt",
    "/ingestions/orders",
    "/ingestions/orders/edit",
    "/transformations",
    "/transformations/new-transformation",
    "/transformations/new-transformation/dbt",
    "/transformations/marts",
    "/transformations/marts/edit",
    "/runs",
    "/runs/12",
    "/settings",
  ];
  for (const page of pages) {
    expect(matches(`/p/sales${page}`)).toContain("/_app/p/$project");
  }
});
