import { expect, test } from "bun:test";
import { quoteIdentifier, selectAll, splitReason } from "#/lib/sql.ts";

test("a name is quoted when SQL would not take it as it is", () => {
  for (const name of ["orders", "Order_2", "_x", "timestamp", "name", "position"])
    expect(quoteIdentifier(name)).toBe(name);
  expect(quoteIdentifier("order")).toBe('"order"');
  expect(quoteIdentifier("Select")).toBe('"Select"');
  expect(quoteIdentifier("left")).toBe('"left"');
  expect(quoteIdentifier("2026")).toBe('"2026"');
  expect(quoteIdentifier("unit price")).toBe('"unit price"');
  expect(quoteIdentifier('5" pipe')).toBe('"5"" pipe"');
  expect(quoteIdentifier("größe")).toBe('"größe"');
  expect(quoteIdentifier("")).toBe('""');
});

test("a table is selected by its whole name", () => {
  expect(selectAll(["lake", "raw", "order"])).toBe('SELECT *\nFROM lake.raw."order"');
});

test("the SQL that a reason quotes is apart from the reason", () => {
  expect(splitReason('Binder Error: no column "x"\n\nLINE 2: WHERE x\n              ^')).toEqual({
    reason: 'Binder Error: no column "x"',
    excerpt: "LINE 2: WHERE x\n              ^",
  });
  expect(splitReason("Only one SELECT is allowed.")).toEqual({ reason: "Only one SELECT is allowed." });
});
