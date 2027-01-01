import { useState } from "react";
import type { RunEvent } from "#/api";
import { Button } from "#/components/ui/Button";
import { cn } from "#/lib/cn";
import { timeOfDay } from "#/lib/format.ts";
import { fieldsOf } from "#/lib/runs.ts";

const LAST = 14;

export function RunEvents({ events, cut, active }: { events: RunEvent[]; cut: boolean; active: boolean }) {
  const [all, setAll] = useState(false);
  if (events.length === 0)
    return <p className="m-0 text-muted">{active ? "None yet." : "The tool wrote no events."}</p>;
  const first = all ? 0 : Math.max(0, events.length - LAST);
  return (
    <div className="flex flex-col gap-3">
      {cut && <p className="m-0 text-muted text-sm">There were more events than the 5 MB that are kept.</p>}
      {events.length > LAST && (
        <Button type="button" variant="link" className="self-end" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? `Show the last ${LAST}` : `Show all ${events.length}`}
        </Button>
      )}
      <ol className="m-0 flex list-none flex-col rounded-md border border-border bg-surface p-0">
        {events.slice(first).map((event, index) => (
          <li
            key={first + index}
            className="grid grid-cols-[5.5rem_10rem_minmax(0,1fr)] items-baseline gap-2 border-border border-b px-3 py-1.5 text-sm last:border-0"
          >
            <time className="text-muted tabular-nums" dateTime={event.at}>
              {timeOfDay(event.at)}
            </time>
            <span className={cn("truncate font-semibold", event.event.event === "error" && "text-fail")}>
              {String(event.event.event)}
            </span>
            <span className="truncate text-muted tabular-nums" title={fieldsOf(event)}>
              {fieldsOf(event)}
            </span>
          </li>
        ))}
      </ol>
    </div>
  );
}
