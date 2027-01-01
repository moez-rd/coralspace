import { expect, test } from "bun:test";
import { inUnit, mib, splitMemory } from "#/lib/memory.ts";

test("memory counts in MiB, whatever its unit", () => {
  expect(mib("2 GiB")).toBe(2048);
  expect(mib("512 MiB")).toBe(512);
  expect(mib("0 GiB")).toBe(0);
});

test("an amount is split from its unit, which is GiB while there is none", () => {
  expect(splitMemory("512 MiB")).toEqual({ amount: "512", unit: "MiB" });
  expect(splitMemory("")).toEqual({ amount: "", unit: "GiB" });
});

test("memory in another unit, if that is a whole number", () => {
  expect(inUnit("2 GiB", "MiB")).toBe("2048");
  expect(inUnit("2048 MiB", "GiB")).toBe("2");
  expect(inUnit("512 MiB", "GiB")).toBe("");
});
