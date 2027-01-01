import { ensureSyntaxTree, syntaxTree } from "@codemirror/language";
import type { EditorState } from "@codemirror/state";
import { quoteIdentifier, quotePath } from "#/lib/sql.ts";

export type CatalogName = { kind: "table"; path: string[] } | { kind: "column"; name: string };

export const shortName = (name: CatalogName) => (name.kind === "table" ? (name.path.at(-1) ?? "") : name.name);

/**
 * What puts `name` in place of `from` to `to`, apart from the words around it as one would type it. `follows` says
 * that it comes right after another name that was put in, as in a list.
 */
export function insertion(
  state: EditorState,
  { from, to }: { from: number; to: number },
  name: CatalogName,
  follows: boolean,
) {
  const text = name.kind === "table" ? quotePath(name.path) : quoteIdentifier(name.name);
  const quoted = isInString(state, from);
  const before = state.sliceDoc(Math.max(0, from - 2), from);
  const after = state.sliceDoc(to, to + 2);
  // Inside a string, a quote is its edge and not a word.
  const word = quoted ? /[\p{L}\p{N}_)\]*]$/u : /[\p{L}\p{N}_)\]*"']$/u;
  const lead = follows ? ", " : word.test(before) ? " " : "";
  const trail = (quoted ? /^[\p{L}\p{N}_]/u : /^[\p{L}\p{N}_"']/u).test(after) ? " " : "";
  return { insert: lead + text + trail, cursor: from + lead.length + text.length };
}

function isInString(state: EditorState, at: number) {
  const node = (ensureSyntaxTree(state, at, 200) ?? syntaxTree(state)).resolveInner(at, -1);
  if (node.name !== "String" || node.from >= at) return false;
  const text = state.sliceDoc(node.from, node.to);
  return at < node.to || text.length < 2 || !text.endsWith("'");
}
