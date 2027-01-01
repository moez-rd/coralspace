import { type KeyboardEvent, type PointerEvent, type ReactNode, useLayoutEffect, useRef, useState } from "react";
import { cn } from "#/lib/cn";

const MIN_TOP = 80;
const MIN_BOTTOM = 160;
const DEFAULT_TOP = 192;
const STEP = 16;

const storageKey = (name: string) => `coralspace:rows:${name}`;

function loadHeight(name: string) {
  try {
    return Number(localStorage.getItem(storageKey(name))) || DEFAULT_TOP;
  } catch {
    return DEFAULT_TOP;
  }
}

/** Two parts above each other with a divider to drag. The height stays in this browser. */
export function SplitRows({
  name,
  label,
  top,
  children,
}: {
  /** Which page's, for the saved height. */
  name: string;
  label: string;
  top: ReactNode;
  children: ReactNode;
}) {
  const [wanted, setWanted] = useState(() => loadHeight(name));
  const [space, setSpace] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  const drag = useRef<{ startY: number; startHeight: number } | null>(null);

  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const measure = () => setSpace(el.clientHeight);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const max = Math.max(MIN_TOP, space - MIN_BOTTOM);
  const clamp = (height: number) => Math.min(max, Math.max(MIN_TOP, Math.round(height)));
  // A short window shows less than was chosen, without forgetting the choice.
  const height = clamp(wanted);

  function save(next: number) {
    try {
      localStorage.setItem(storageKey(name), String(next));
    } catch {
      // Without storage, as in some private windows, it starts at its default.
    }
  }
  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const heights: Record<string, number> = {
      ArrowUp: height - STEP,
      ArrowDown: height + STEP,
      Home: MIN_TOP,
      End: max,
    };
    if (!(event.key in heights)) return;
    event.preventDefault();
    const next = clamp(heights[event.key] ?? height);
    setWanted(next);
    save(next);
  }
  function onPointerDown(event: PointerEvent<HTMLDivElement>) {
    event.currentTarget.setPointerCapture(event.pointerId);
    drag.current = { startY: event.clientY, startHeight: height };
  }
  function onPointerMove(event: PointerEvent<HTMLDivElement>) {
    if (drag.current) setWanted(clamp(drag.current.startHeight + event.clientY - drag.current.startY));
  }
  function onPointerUp() {
    if (!drag.current) return;
    drag.current = null;
    save(height);
  }

  return (
    <div ref={box} className="flex min-h-0 flex-1 flex-col">
      <div className="shrink-0" style={{ height }}>
        {top}
      </div>
      {/* biome-ignore lint/a11y/useSemanticElements: an hr cannot be moved. */}
      <div
        role="separator"
        aria-orientation="horizontal"
        aria-label={label}
        aria-valuenow={height}
        aria-valuemin={MIN_TOP}
        aria-valuemax={max}
        tabIndex={0}
        onKeyDown={onKeyDown}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerUp}
        className={cn(
          "relative z-20 h-px shrink-0 cursor-row-resize touch-none bg-border outline-none",
          'before:absolute before:inset-x-0 before:-top-1 before:h-[9px] before:content-[""]',
          "hover:bg-accent focus-visible:h-[3px] focus-visible:bg-accent active:bg-accent",
        )}
      />
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">{children}</div>
    </div>
  );
}
