import { expect, test } from "bun:test";
import { when } from "#/lib/format.ts";

test("a time shows only what sets it apart from now", () => {
  const now = new Date(2026, 0, 2, 9, 30);
  expect(when(new Date(2026, 0, 2, 0, 5).toISOString(), now)).toBe("00:05");
  expect(when(new Date(2026, 0, 1, 23, 59).toISOString(), now)).toBe("1 Jan, 23:59");
  expect(when(new Date(2025, 11, 29, 14, 2).toISOString(), now)).toBe("29 Dec 2025, 14:02");
});
