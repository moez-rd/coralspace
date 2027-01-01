import type { SqlRequest } from "#/api";

export type RowLimit = NonNullable<SqlRequest["rowLimit"]>;

export const ROW_LIMITS: RowLimit[] = [100, 1000, 10_000];

// What DuckDB does not take as the name of a column without quotes.
const WORDS = new Set(
  `
  all analyse analyze and anti any array as asc asof asymmetric at authorization binary both by case cast
  check collate collation column concurrently constraint create cross default deferrable desc describe
  distinct do else end except false fetch for foreign freeze from full glob group having ilike in initially
  inner intersect into is isnull join lambda lateral leading left like limit natural not notnull null offset
  on only or order outer overlaps pivot pivot_longer pivot_wider placing positional primary qualify references
  returning right select semi show similar some summarize symmetric table tablesample then to trailing true
  union unique unpack unpivot using variadic verbose when where window with
  `.match(/\w+/g),
);

export function quoteIdentifier(name: string) {
  const plain = /^[A-Za-z_][A-Za-z0-9_]*$/.test(name) && !WORDS.has(name.toLowerCase());
  return plain ? name : `"${name.replaceAll('"', '""')}"`;
}

/** The name of a table in SQL, from its catalog on. */
export const quotePath = (path: string[]) => path.map(quoteIdentifier).join(".");

export const selectAll = (path: string[]) => `SELECT *\nFROM ${quotePath(path)}`;

const draftKey = (project: string) => `coralspace:sql:${project}`;

/** The SQL that this tab last held for the project. Each tab has its own. */
export function loadDraft(project: string) {
  try {
    return sessionStorage.getItem(draftKey(project)) ?? "";
  } catch {
    return "";
  }
}

export function saveDraft(project: string, sql: string) {
  try {
    sessionStorage.setItem(draftKey(project), sql);
  } catch {
    // Without storage, as in some private windows, it lasts as long as the page.
  }
}

/** DuckDB's reason, apart from the line of the SQL that it quotes with a mark under the fault. */
export function splitReason(message: string) {
  const at = message.search(/\n+LINE \d+: /);
  return at < 0
    ? { reason: message }
    : { reason: message.slice(0, at), excerpt: message.slice(at).replace(/^\n+/, "") };
}
