import { expect, test } from "bun:test";
import type { SqlResult } from "#/api";
import { cellText, toCsv } from "#/lib/results.ts";

// As serve writes it.
const answer = `{
  "columns": [
    {"name": "id", "type": "BIGINT"}, {"name": "amount", "type": "DECIMAL(12,2)"}, {"name": "ratio", "type": "DOUBLE"},
    {"name": "at", "type": "TIMESTAMP WITH TIME ZONE"}, {"name": "note", "type": "VARCHAR"}, {"name": "tags", "type": "BIGINT[]"}
  ],
  "rows": [
    [9007199254740991, "10.50", 0.1, "2026-12-30 10:10:00.25+00:00", "a, \\"b\\"\\r\\nc", [1, null, "9007199254740993"]],
    ["9007199254740993", "0.00", "nan", null, "", []],
    [null, null, null, null, "null", null]
  ],
  "durationMs": 12
}`;
const result: SqlResult = JSON.parse(answer);

test("each cell shows the exact value that serve gave", () => {
  expect(result.rows[0]?.map(cellText)).toEqual([
    "9007199254740991",
    "10.50",
    "0.1",
    "2026-12-30 10:10:00.25+00:00",
    'a, "b"\r\nc',
    '[1,null,"9007199254740993"]',
  ]);
  expect(result.rows[1]?.slice(0, 3).map(cellText)).toEqual(["9007199254740993", "0.00", "nan"]);
});

test("the CSV holds the rows shown, each value as in its cell, and tells NULL from empty text", () => {
  expect(toCsv(result)).toBe(
    [
      "id,amount,ratio,at,note,tags",
      '9007199254740991,10.50,0.1,2026-12-30 10:10:00.25+00:00,"a, ""b""\r\nc","[1,null,""9007199254740993""]"',
      '9007199254740993,0.00,nan,,"",[]',
      ",,,,null,",
      "",
    ].join("\r\n"),
  );
});

test("the CSV keeps two columns of one name, and quotes a name as a value", () => {
  const columns = ["id", "id", 'max("x")'].map((name) => ({ name, type: "INTEGER" }));
  expect(toCsv({ columns, rows: [[1, 2, 3]] })).toBe('id,id,"max(""x"")"\r\n1,2,3\r\n');
});
