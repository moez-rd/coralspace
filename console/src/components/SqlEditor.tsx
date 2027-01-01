import { defaultKeymap, history, historyKeymap, insertNewlineAndIndent } from "@codemirror/commands";
import { sql } from "@codemirror/lang-sql";
import { syntaxHighlighting } from "@codemirror/language";
import { EditorState } from "@codemirror/state";
import { drawSelection, EditorView, keymap, lineNumbers, placeholder } from "@codemirror/view";
import { useEffect, useRef } from "react";
import { highlightStyle } from "#/lib/highlight";
import type { NameTarget } from "#/lib/nameTarget.ts";

const theme = EditorView.theme({
  "&": { height: "100%", backgroundColor: "var(--code-bg)", color: "var(--text)", fontSize: "var(--text-code)" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "1.25rem" },
  ".cm-content": { padding: "12px 0", caretColor: "var(--text)" },
  ".cm-gutters": { backgroundColor: "var(--code-bg)", color: "var(--muted)", border: "none" },
  ".cm-activeLine": { backgroundColor: "transparent" },
  "&.cm-focused": { outline: "none" },
  ".cm-placeholder": { color: "var(--muted)" },
  ".cm-cursor": { borderLeftColor: "var(--text)" },
  // While the focus is in the catalog panel: where its names go.
  "&[data-name-target]:not(.cm-focused) > .cm-scroller > .cm-cursorLayer .cm-cursor": {
    display: "block",
    borderLeft: "2px solid var(--accent)",
  },
  ".cm-selectionBackground, &.cm-focused .cm-selectionBackground": { backgroundColor: "var(--info-bg) !important" },
});

export function SqlEditor({
  value,
  onChange,
  onRun,
  label,
  target,
}: {
  value: string;
  onChange: (value: string) => void;
  onRun: () => void;
  label: string;
  target: NameTarget;
}) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const handlers = useRef({ onChange, onRun });
  handlers.current = { onChange, onRun };

  // biome-ignore lint/correctness/useExhaustiveDependencies: made once. A value from outside comes in below.
  useEffect(() => {
    if (!host.current) return;
    const v = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: value,
        extensions: [
          lineNumbers(),
          history(),
          drawSelection(),
          keymap.of([
            {
              key: "Mod-Enter",
              run: () => {
                handlers.current.onRun();
                return true;
              },
            },
            { key: "Enter", run: insertNewlineAndIndent },
            ...defaultKeymap,
            ...historyKeymap,
          ]),
          sql(),
          syntaxHighlighting(highlightStyle),
          theme,
          placeholder("SELECT * FROM catalog.namespace.table"),
          EditorView.contentAttributes.of({ "aria-label": label }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) {
              handlers.current.onChange(u.state.doc.toString());
              target.changed();
            }
            if (u.view.hasFocus && (u.focusChanged || u.selectionSet)) target.use();
          }),
        ],
      }),
    });
    view.current = v;
    const leave = target.add(v);
    return () => {
      leave();
      v.destroy();
    };
  }, []);

  useEffect(() => {
    const v = view.current;
    if (v && v.state.doc.toString() !== value) {
      v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: value } });
      target.replaced();
    }
  }, [value, target]);

  return <div ref={host} className="h-full min-h-0" />;
}
