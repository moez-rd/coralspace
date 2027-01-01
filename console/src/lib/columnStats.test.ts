import { expect, test } from "bun:test";
import { columnKind, columnStats, formatMean, formatShare, HISTOGRAM_BINS } from "./columnStats";

test("a column is summed up by its SQL type", () => {
  for (const type of [
    "TINYINT",
    "INTEGER",
    "BIGINT",
    "HUGEINT",
    "UBIGINT",
    "UTINYINT",
    "BIGNUM",
    "FLOAT",
    "DOUBLE",
    "DECIMAL(12,2)",
  ]) {
    expect([type, columnKind(type)]).toEqual([type, "number"]);
  }
  for (const type of ["VARCHAR", "ENUM", "UUID"]) expect(columnKind(type)).toBe("string");
  expect(columnKind("BOOLEAN")).toBe("boolean");
  for (const type of ["DATE", "TIMESTAMP", "TIMESTAMP_NS", "TIMESTAMP WITH TIME ZONE"])
    expect(columnKind(type)).toBe("time");
  for (const type of [
    "BIGINT[]",
    "DECIMAL(12,2)[3]",
    "STRUCT(a INTEGER)",
    "MAP(DATE, DATE)",
    "BLOB",
    "INTERVAL",
    "TIME",
    "JSON",
  ]) {
    expect([type, columnKind(type)]).toEqual([type, "other"]);
  }
});

test("a number column has min, max, mean and a histogram of ten bars", () => {
  const stats = columnStats("INTEGER", [1, 2, 3, 4, 10, null]);
  expect(stats).toMatchObject({ kind: "number", rows: 6, nulls: 1, min: "1", max: "10", mean: 4, notFinite: 0 });
  if (stats.kind !== "number") throw new Error("not a number column");
  expect(stats.histogram).toHaveLength(HISTOGRAM_BINS);
  expect(stats.histogram.reduce((a, b) => a + b, 0)).toBe(5);
  expect(stats.histogram[0]).toBe(1);
  expect(stats.histogram[HISTOGRAM_BINS - 1]).toBe(1);
});

test("min and max of a decimal are written as in the cells", () => {
  const stats = columnStats("DECIMAL(12,2)", ["20.50", "3.10", "100.00"]);
  expect(stats).toMatchObject({ min: "3.10", max: "100.00" });
});

test("min and max of integers past 2^53 are exact", () => {
  const stats = columnStats("BIGINT", ["9007199254740993", "9007199254740992", "9007199254740995", "9007199254740994"]);
  expect(stats).toMatchObject({ min: "9007199254740992", max: "9007199254740995" });
});

test("NaN and infinity are counted apart, and left out of the rest", () => {
  const stats = columnStats("DOUBLE", [1.5, "nan", "inf", "-inf", 2.5]);
  expect(stats).toMatchObject({ min: "1.5", max: "2.5", mean: 2, notFinite: 3 });
  if (stats.kind !== "number") throw new Error("not a number column");
  expect(stats.histogram.reduce((a, b) => a + b, 0)).toBe(2);
});

test("a number column with one value, only nulls or no finite number has no error", () => {
  expect(columnStats("INTEGER", [7, 7, 7])).toMatchObject({ min: "7", max: "7", mean: 7, histogram: [3] });
  expect(columnStats("INTEGER", [null, null])).toMatchObject({ nulls: 2, min: undefined, histogram: [] });
  expect(columnStats("DOUBLE", ["nan", "inf"])).toMatchObject({ notFinite: 2, mean: undefined, histogram: [] });
  expect(columnStats("INTEGER", [])).toMatchObject({ rows: 0, nulls: 0, histogram: [] });
});

test("a string column has its distinct count and five most common values", () => {
  const values = ["a", "a", "a", "b", "b", "c", "d", "a", "b", "e", "f", null];
  const stats = columnStats("VARCHAR", values);
  if (stats.kind !== "string") throw new Error("not a string column");
  expect(stats.distinct).toBe(6);
  expect(stats.top.map(({ value }) => value)).toEqual(["a", "b", "c", "d", "e"]);
  expect(stats.top[0]).toEqual({ value: "a", count: 4 });
  expect(stats.rest).toBe(11 - 4 - 3 - 1);
  expect(stats.nulls).toBe(1);
});

test("a string column with more than half of its values distinct has no bar", () => {
  expect(columnStats("VARCHAR", ["a", "a", "b", "b"])).toMatchObject({ showBar: true });
  expect(columnStats("VARCHAR", ["a", "b", "c", "c"])).toMatchObject({ showBar: false });
  expect(columnStats("VARCHAR", [null, null])).toMatchObject({ distinct: 0, showBar: false, top: [] });
});

test("an empty string is a value of its own", () => {
  expect(columnStats("VARCHAR", ["", "", "x"])).toMatchObject({
    distinct: 2,
    top: [
      { value: "", count: 2 },
      { value: "x", count: 1 },
    ],
  });
});

test("a boolean column counts true and false", () => {
  expect(columnStats("BOOLEAN", [true, false, true, null])).toMatchObject({ trueCount: 2, falseCount: 1, nulls: 1 });
});

test("a date column has its earliest and latest values as in the cells", () => {
  const stats = columnStats("TIMESTAMP", ["2026-12-03 08:00:00", "2026-12-01 07:00:00", null, "2026-12-20 09:30:00"]);
  expect(stats).toMatchObject({ earliest: "2026-12-01 07:00:00", latest: "2026-12-20 09:30:00", nulls: 1 });
  if (stats.kind !== "time") throw new Error("not a time column");
  expect(stats.histogram).toHaveLength(HISTOGRAM_BINS);
  expect(columnStats("DATE", ["2026-12-01"])).toMatchObject({ histogram: [1] });
});

test("an array, map or struct column counts only its nulls", () => {
  expect(columnStats("VARCHAR[]", [["a"], null, []])).toEqual({ kind: "other", rows: 3, nulls: 1 });
});

test("a share is never 0% or 100% unless it is", () => {
  expect(formatShare(0, 10)).toBe("0%");
  expect(formatShare(1, 1000)).toBe("<1%");
  expect(formatShare(999, 1000)).toBe(">99%");
  expect(formatShare(10, 10)).toBe("100%");
  expect(formatShare(1, 3)).toBe("33%");
  expect(formatShare(0, 0)).toBe("0%");
});

test("a mean keeps two decimals, or three significant digits below 1", () => {
  expect(formatMean(1234.5678)).toBe("1,234.57");
  expect(formatMean(0.000123456)).toBe("0.000123");
  expect(formatMean(0)).toBe("0");
});
