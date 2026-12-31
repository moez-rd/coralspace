import { expect, test } from "bun:test";
import { holds } from "#/lib/objects.ts";

test("an object holds itself and what its name starts", () => {
  expect(["lake", "lake.raw", "lake.raw.orders"].filter((other) => holds("lake", other))).toHaveLength(3);
  expect(["lake.raw", "lake.raw.orders"].filter((other) => holds("lake.raw", other))).toHaveLength(2);
});

test("an object holds neither what is wider nor a name that only begins alike", () => {
  expect(["lake", "lake.raw2", "lake.marts", "lake2.raw"].filter((other) => holds("lake.raw", other))).toEqual([]);
});
