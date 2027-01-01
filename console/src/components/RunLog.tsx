import { memo, useLayoutEffect, useRef, useState } from "react";
import { hangOf } from "#/lib/runs.ts";

const BLOCK = 500;

/** Fills its column and scrolls inside. At its end, it stays there as lines come. */
export function RunLog({ log, cut, active }: { log: string; cut: boolean; active: boolean }) {
  const box = useRef<HTMLElement>(null);
  const [atEnd, setAtEnd] = useState(true);
  // biome-ignore lint/correctness/useExhaustiveDependencies: it scrolls when the log grows.
  useLayoutEffect(() => {
    if (atEnd && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [log, atEnd]);
  if (!log) return <p className="m-0 text-muted">{active ? "Nothing yet." : "The tool wrote no log."}</p>;
  const lines = log.replace(/\n$/, "").split("\n");
  const blocks = Array.from({ length: Math.ceil(lines.length / BLOCK) }, (_, index) =>
    lines.slice(index * BLOCK, (index + 1) * BLOCK).join("\n"),
  );
  return (
    <>
      {cut && <p className="m-0 text-muted text-sm">The log was cut at 5 MB.</p>}
      <section
        ref={box}
        aria-label="Log"
        // biome-ignore lint/a11y/noNoninteractiveTabindex: the box takes the focus, so that the keyboard scrolls it.
        tabIndex={0}
        onScroll={({ currentTarget: { scrollHeight, scrollTop, clientHeight } }) =>
          setAtEnd(scrollHeight - scrollTop - clientHeight < 24)
        }
        className="min-h-0 flex-1 overflow-y-auto whitespace-pre-wrap rounded-md border border-border bg-code-bg p-3 font-mono text-code wrap-anywhere"
      >
        {blocks.map((block, index) => (
          <Lines key={index} text={block} />
        ))}
      </section>
    </>
  );
}

/** Kept as it is while the log grows after it: a log may have a hundred thousand lines. */
const Lines = memo(function Lines({ text }: { text: string }) {
  return text.split("\n").map((line, index) => {
    const hang = `${hangOf(line)}ch`;
    return (
      <div key={index} style={{ paddingLeft: hang, textIndent: `-${hang}` }}>
        {line || " "}
      </div>
    );
  });
});
