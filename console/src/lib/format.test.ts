import { expect, test } from "bun:test";
import { ago, bytes, duration, plural, preciseDuration, when } from "#/lib/format.ts";

test("a time shows only what sets it apart from now", () => {
  const now = new Date(2026, 0, 2, 9, 30);
  expect(when(new Date(2026, 0, 2, 0, 5).toISOString(), now)).toBe("00:05");
  expect(when(new Date(2026, 0, 1, 23, 59).toISOString(), now)).toBe("1 Jan, 23:59");
  expect(when(new Date(2025, 11, 29, 14, 2).toISOString(), now)).toBe("29 Dec 2025, 14:02");
});

test("an age shows in its largest unit, and never as more than it is", () => {
  const now = new Date(2026, 0, 31, 12);
  const after = (seconds: number) => ago(new Date(now.getTime() - seconds * 1000).toISOString(), now);
  expect([-5, 0, 59].map(after)).toEqual(["just now", "just now", "just now"]);
  expect([60, 119, 3599].map(after)).toEqual(["1 min ago", "1 min ago", "59 min ago"]);
  expect([3600, 86_399].map(after)).toEqual(["1 h ago", "23 h ago"]);
  expect([86_400, 30 * 86_400].map(after)).toEqual(["1 day ago", "30 days ago"]);
});

test("a size shows two digits or more, in the unit that keeps it short", () => {
  expect([0, 1, 1023].map(bytes)).toEqual(["0 B", "1 B", "1,023 B"]);
  expect([1024, 1536, 10_137, 100_352].map(bytes)).toEqual(["1 KB", "1.5 KB", "9.9 KB", "98 KB"]);
  expect([1024 ** 2 - 1, 1024 ** 3, 1024 ** 5, 5000 * 1024 ** 5].map(bytes)).toEqual([
    "1 MB",
    "1 GB",
    "1 PB",
    "5,000 PB",
  ]);
});

test("one is not many", () => {
  expect([0, 1, 12_486].map((n) => plural(n, "row"))).toEqual(["0 rows", "1 row", "12,486 rows"]);
});

test("a duration shows its two largest units", () => {
  expect(duration(-5)).toBe("0 s");
  expect(duration(59_400)).toBe("59 s");
  expect(duration(59_600)).toBe("1 min 0 s");
  expect(duration(125_000)).toBe("2 min 5 s");
  expect(duration(3_780_000)).toBe("1 h 3 min");
});

test("a short time is precise", () => {
  expect(preciseDuration(0.4)).toBe("0 ms");
  expect(preciseDuration(420)).toBe("420 ms");
  expect(preciseDuration(999.7)).toBe("1.0 s");
  expect(preciseDuration(1840)).toBe("1.8 s");
  expect(preciseDuration(59_960)).toBe("1 min 0 s");
  expect(preciseDuration(125_000)).toBe("2 min 5 s");
});
