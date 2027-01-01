import type { Run, RunEvent, RunSummary } from "#/api";
import { duration } from "#/lib/format.ts";

/** A run's state for the user: a running one that was cancelled still has to stop. */
export type ShownState = RunSummary["state"] | "cancelling";

export function isActive({ state }: Pick<RunSummary, "state">) {
  return state === "queued" || state === "running";
}

export function shownState(run: Pick<RunSummary, "state" | "cancelRequested">): ShownState {
  return run.cancelRequested && isActive(run) ? "cancelling" : run.state;
}

export const REASONS: Record<NonNullable<RunSummary["reason"]>, string> = {
  tool_error: "tool error",
  out_of_memory: "out of memory",
  time_limit: "past its time limit",
  no_result: "no result",
  interrupted: "stopped by the platform",
  lost: "stopped by the platform",
  not_started: "could not start",
  over_quota: "over the memory quota",
};

/** What a queued run waits for, if it cannot start yet. */
export function waitOf({ waitsFor }: Pick<RunSummary, "waitsFor">) {
  if (!waitsFor) return undefined;
  return waitsFor.for === "run" ? `waits for run #${waitsFor.run}` : "waits for memory";
}

/** What a failed run's reason means, and what to do about it. */
export function explain({ reason, memory, timeLimit, exitCode }: Run) {
  switch (reason) {
    case "out_of_memory":
      return `It ran out of its ${memory} of memory. An owner can raise it.`;
    case "time_limit":
      return `It ran past its time limit of ${timeLimit} and was stopped.`;
    case "no_result":
      return "The tool stopped without saying what it wrote. Tables may hold part of it.";
    case "over_quota":
      return `It takes ${memory}. The project’s memory quota was lowered below that while it waited. An owner can lower its memory, or ask a platform admin for more.`;
    case "not_started":
      return "The platform could not start the tool. Run it again. If that fails too, ask whoever operates the platform: its log says why.";
    case "interrupted":
    case "lost":
      return "The platform stopped while this ran. Tables may hold part of what it wrote. Run it again.";
    default:
      return exitCode ? `The tool failed with exit code ${exitCode}.` : "The tool failed.";
  }
}

/** "2 min 5 s", up to now for a run that goes on. */
export function took({ startedAt, endedAt }: Pick<RunSummary, "startedAt" | "endedAt">, now = new Date()) {
  if (!startedAt) return "—";
  return duration((endedAt ? Date.parse(endedAt) : now.getTime()) - Date.parse(startedAt));
}

/** An event's fields but its name: `table=orders  rows=21`. */
export function fieldsOf({ event: { event: _, ...fields } }: RunEvent) {
  return Object.entries(fields)
    .map(([name, value]) => `${name}=${typeof value === "string" ? value : JSON.stringify(value)}`)
    .join("  ");
}

/** How far the rest of a long log line hangs, in characters: past its time and level, or else past its own indent. */
export function hangOf(line: string) {
  const stamp = /^\d{4}-\d\d-\d\dT\S+\s+[A-Z]+\s+/.exec(line);
  return stamp ? stamp[0].length : line.search(/\S|$/) + 2;
}
