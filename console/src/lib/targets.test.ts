import { expect, test } from "bun:test";
import type { Grant } from "#/api";
import { canWrite, destinationOf, usesOf } from "#/lib/targets.ts";

const grant = (id: string, level: Grant["level"], object: string) =>
  ({ principal: { kind: "service_account", id, name: id }, level, object }) as Grant;

test("an account writes to a namespace with write on it or on its catalog", () => {
  expect(canWrite([grant("loader", "write", "lake.raw")], "loader", "lake.raw")).toBe(true);
  expect(canWrite([grant("loader", "write", "lake")], "loader", "lake.raw")).toBe(true);
});

test("neither read, nor a part of the namespace, nor another's grant is enough", () => {
  const grants = [
    grant("loader", "read", "lake"),
    grant("loader", "write", "lake.raw.orders"),
    grant("loader", "write", "lake.ra"),
    grant("spark", "write", "lake"),
  ];
  expect(canWrite(grants, "loader", "lake.raw")).toBe(false);
});

test("a connection is used by the ingestions and transformations that name it", () => {
  const targets = {
    ingestion: [
      { name: "crm", connection: "shop" },
      { name: "visits", connection: "web" },
    ],
    transformation: [{ name: "marts", connection: "shop" }],
  };
  expect(usesOf("shop", targets)).toEqual([
    { kind: "ingestion", name: "crm" },
    { kind: "transformation", name: "marts" },
  ]);
  expect(usesOf("sho", targets)).toEqual([]);
});

test("an address without a destination, or with a wrong one, names none", () => {
  expect(destinationOf({ catalog: "lake", namespace: 7 })).toEqual({ catalog: "lake", namespace: undefined });
});
