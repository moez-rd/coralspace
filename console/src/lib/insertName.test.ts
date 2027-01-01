import { expect, test } from "bun:test";
import { sql } from "@codemirror/lang-sql";
import { EditorState } from "@codemirror/state";
import { type CatalogName, insertion } from "#/lib/insertName.ts";

const orders: CatalogName = { kind: "table", path: ["lake", "raw", "orders"] };
const id: CatalogName = { kind: "column", name: "id" };

/** The SQL after `name` went in at the mark `|`, or in place of what is between two of them. */
function put(text: string, name: CatalogName, follows = false) {
  const [before = "", ...rest] = text.split("|");
  const selected = rest.length > 1 ? (rest[0] ?? "") : "";
  const after = rest.at(-1) ?? "";
  const state = EditorState.create({ doc: before + selected + after, extensions: [sql()] });
  const { insert, cursor } = insertion(
    state,
    { from: before.length, to: before.length + selected.length },
    name,
    follows,
  );
  const whole = before + insert + after;
  return `${whole.slice(0, cursor)}|${whole.slice(cursor)}`;
}

test("a name goes in apart from the words around it", () => {
  expect(put("SELECT * FROM |", orders)).toBe("SELECT * FROM lake.raw.orders|");
  expect(put("SELECT * FROM|", orders)).toBe("SELECT * FROM lake.raw.orders|");
  expect(put("SELECT |FROM x", id)).toBe("SELECT id| FROM x");
  expect(put("SELECT sum(|)", id)).toBe("SELECT sum(id|)");
  expect(put("SELECT o.| FROM o", id)).toBe("SELECT o.id| FROM o");
  expect(put("SELECT |old| FROM x", id)).toBe("SELECT id| FROM x");
});

test("names put in one after the other are a list", () => {
  expect(put("SELECT id|", { kind: "column", name: "order" }, true)).toBe('SELECT id, "order"|');
});

test("a name inside a string keeps to its edges", () => {
  expect(put("SELECT '|'", id)).toBe("SELECT 'id|'");
  expect(put("SELECT 'a'|", id)).toBe("SELECT 'a' id|");
});
