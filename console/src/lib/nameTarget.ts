import { isolateHistory } from "@codemirror/commands";
import type { Text } from "@codemirror/state";
import type { EditorView } from "@codemirror/view";
import { type CatalogName, insertion, shortName } from "#/lib/insertName.ts";

interface NameTargetState {
  /** Null in an editor not used yet, which takes a name at its end. */
  line: number | null;
  /** What just happened, for a few seconds. `id` tells two of the same apart. */
  message: { text: string; id: number } | null;
}

const MESSAGE_MS = 3000;

/** Where the catalog panel puts a name: into the SQL editor, at its cursor. */
export function createNameTarget() {
  const listeners = new Set<() => void>();
  let view: EditorView | null = null;
  let used = false;
  let panelFocused = false;
  let state: NameTargetState = { line: null, message: null };
  let timer: ReturnType<typeof setTimeout> | undefined;
  let count = 0;
  let last: { kind: CatalogName["kind"]; doc: Text; at: number } | null = null;

  function update(message = state.message) {
    view?.dom.toggleAttribute("data-name-target", panelFocused && used);
    const line = view && used ? view.state.doc.lineAt(view.state.selection.main.from).number : null;
    if (line === state.line && message === state.message) return;
    state = { line, message };
    for (const listener of listeners) listener();
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    getSnapshot: () => state,
    add(added: EditorView) {
      view = added;
      used = false;
      update();
      return () => {
        clearTimeout(timer);
        view = null;
        last = null;
      };
    },
    /** The editor has the focus, or its cursor was moved. */
    use() {
      used = true;
      update();
    },
    changed: () => update(),
    /** All of the SQL was replaced from outside: its cursor is no one's choice. */
    replaced() {
      used = false;
      last = null;
      update();
    },
    setPanelFocused(focused: boolean) {
      panelFocused = focused;
      update();
    },
    element: () => view?.contentDOM ?? null,
    insert(name: CatalogName, { focus }: { focus: boolean }) {
      if (!view) return;
      const before = view.state;
      const end = before.doc.length;
      const { from, to } = used ? before.selection.main : { from: end, to: end };
      const follows = last?.kind === name.kind && last.doc === before.doc && last.at === from && from === to;
      const { insert, cursor } = insertion(before, { from, to }, name, follows);
      used = true;
      view.dispatch({
        changes: { from, to, insert },
        selection: { anchor: cursor },
        // One undo takes back this name and nothing else.
        annotations: isolateHistory.of("full"),
        userEvent: "input",
        scrollIntoView: true,
      });
      last = { kind: name.kind, doc: view.state.doc, at: cursor };
      if (focus) view.focus();
      clearTimeout(timer);
      timer = setTimeout(() => update(null), MESSAGE_MS);
      count += 1;
      update({ text: `Added ${shortName(name)} to the query`, id: count });
    },
  };
}

export type NameTarget = ReturnType<typeof createNameTarget>;
