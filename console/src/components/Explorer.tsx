import { type KeyboardEvent, type PointerEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { Icon } from "#/components/Icon";
import { Button } from "#/components/ui/Button";
import { Tooltip } from "#/components/ui/Tooltip";
import { cn } from "#/lib/cn";

const MIN_WIDTH = 200;
const MAX_WIDTH = 480;
const DEFAULT_WIDTH = 280;
const STEP = 16;

interface PanelState {
  width: number;
  collapsed: boolean;
}

const storageKey = (name: string) => `coralspace:explorer:${name}`;
const clamp = (width: number) => Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, Math.round(width)));

function loadPanel(name: string): PanelState {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey(name)) ?? "null") as Partial<PanelState> | null;
    return { width: clamp(saved?.width ?? DEFAULT_WIDTH), collapsed: saved?.collapsed === true };
  } catch {
    return { width: DEFAULT_WIDTH, collapsed: false };
  }
}

function savePanel(name: string, state: PanelState) {
  try {
    localStorage.setItem(storageKey(name), JSON.stringify(state));
  } catch {
    // Without storage, as in some private windows, the panel starts at its default.
  }
}

/** A panel on the left that resizes by its edge and hides, beside the page's content. Both stay in this browser. */
export function Explorer({
  name,
  title,
  panel,
  footer,
  onPanelFocusChange,
  children,
}: {
  /** Which explorer, for the saved width. */
  name: string;
  title: string;
  panel: ReactNode;
  /** A line below the panel that does not scroll. */
  footer?: ReactNode;
  /** Whether the focus is in the panel, or in a menu opened from it. */
  onPanelFocusChange?: (focused: boolean) => void;
  children: ReactNode;
}) {
  const [state, setState] = useState(() => loadPanel(name));
  const drag = useRef<{ startX: number; startWidth: number } | null>(null);
  const showButton = useRef<HTMLButtonElement>(null);
  const hideButton = useRef<HTMLButtonElement>(null);
  // Hiding or showing the panel removes the focused control: the focus moves to the one that undoes it.
  const moveFocus = useRef(false);
  const lower = title.toLowerCase();

  useEffect(() => {
    if (!moveFocus.current) return;
    moveFocus.current = false;
    (state.collapsed ? showButton : hideButton).current?.focus();
  }, [state.collapsed]);

  function update(next: PanelState) {
    setState(next);
    savePanel(name, next);
  }
  function setCollapsed(collapsed: boolean) {
    moveFocus.current = true;
    update({ ...state, collapsed });
  }

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const widths: Record<string, number> = {
      ArrowLeft: state.width - STEP,
      ArrowRight: state.width + STEP,
      Home: MIN_WIDTH,
      End: MAX_WIDTH,
    };
    if (event.key in widths) {
      event.preventDefault();
      update({ ...state, width: clamp(widths[event.key] ?? state.width) });
    } else if (event.key === "Enter") {
      event.preventDefault();
      setCollapsed(true);
    }
  }
  function onPointerDown(event: PointerEvent<HTMLDivElement>) {
    event.currentTarget.setPointerCapture(event.pointerId);
    drag.current = { startX: event.clientX, startWidth: state.width };
  }
  function onPointerMove(event: PointerEvent<HTMLDivElement>) {
    if (drag.current)
      setState({ ...state, width: clamp(drag.current.startWidth + event.clientX - drag.current.startX) });
  }
  function onPointerUp() {
    if (!drag.current) return;
    drag.current = null;
    savePanel(name, state);
  }

  return (
    <div className="flex min-h-0 flex-1">
      {state.collapsed && (
        <div className="flex shrink-0 flex-col items-center border-r border-border bg-bg px-1.5 pt-3">
          <Tooltip label={`Show ${lower} panel`} side="right">
            <Button
              type="button"
              variant="quiet"
              iconOnly
              aria-label={`Show ${lower} panel`}
              ref={showButton}
              className="border-transparent text-muted hover:text-text"
              onClick={() => setCollapsed(false)}
            >
              <Icon name="panel-open" strokeWidth={2} />
            </Button>
          </Tooltip>
        </div>
      )}
      {/* Hidden rather than gone while collapsed: it comes back as it was. */}
      <aside
        aria-label={title}
        hidden={state.collapsed}
        style={{ width: state.width }}
        onFocus={() => onPanelFocusChange?.(true)}
        onBlur={() => onPanelFocusChange?.(false)}
        className={cn("min-h-0 shrink-0 flex-col bg-bg max-md:max-w-[70vw]", !state.collapsed && "flex")}
      >
        <div className="flex items-center justify-between gap-2 pt-3 pr-3 pb-2 pl-4">
          <h2 className="m-0 truncate">{title}</h2>
          <Tooltip label={`Hide ${lower} panel`}>
            <Button
              type="button"
              variant="quiet"
              size="sm"
              iconOnly
              aria-label={`Hide ${lower} panel`}
              className="size-7 border-transparent text-muted hover:text-text"
              ref={hideButton}
              onClick={() => setCollapsed(true)}
            >
              <Icon name="panel-close" strokeWidth={2} />
            </Button>
          </Tooltip>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto px-2 pt-0.5 pb-3">{panel}</div>
        {footer}
      </aside>
      {!state.collapsed && (
        // biome-ignore lint/a11y/useSemanticElements: an hr cannot be moved.
        <div
          role="separator"
          aria-orientation="vertical"
          aria-label={`Resize ${lower} panel`}
          aria-valuenow={state.width}
          aria-valuemin={MIN_WIDTH}
          aria-valuemax={MAX_WIDTH}
          tabIndex={0}
          onKeyDown={onKeyDown}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={onPointerUp}
          className={cn(
            "relative w-px shrink-0 cursor-col-resize touch-none bg-border outline-none",
            // A wider hit area than the 1px line, and the accent line while in use.
            'before:absolute before:inset-y-0 before:-left-1 before:w-[9px] before:content-[""]',
            "hover:bg-accent focus-visible:w-[3px] focus-visible:bg-accent active:bg-accent",
          )}
        />
      )}
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">{children}</div>
    </div>
  );
}
