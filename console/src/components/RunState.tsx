import type { RunSummary } from "#/api";
import { Badge, type BadgeTone } from "#/components/ui/Badge";
import { REASONS, type ShownState, shownState } from "#/lib/runs.ts";

const TONES: Record<ShownState, BadgeTone> = {
  queued: "neutral",
  running: "info",
  cancelling: "warn",
  succeeded: "ok",
  failed: "fail",
  cancelled: "neutral",
};

export function StateBadge({ run }: { run: Pick<RunSummary, "state" | "cancelRequested"> }) {
  const state = shownState(run);
  return (
    <Badge tone={TONES[state]}>
      {state === "running" && (
        <span
          aria-hidden="true"
          className="size-2.5 rounded-full border-[1.5px] border-current border-t-transparent motion-safe:animate-spin"
        />
      )}
      {state}
    </Badge>
  );
}

/** A run's state, with the reason beside it if it failed. */
export function RunState({ run }: { run: Pick<RunSummary, "state" | "cancelRequested" | "reason"> }) {
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      <StateBadge run={run} />
      {run.reason && <span className="text-muted text-sm">{REASONS[run.reason]}</span>}
    </span>
  );
}
