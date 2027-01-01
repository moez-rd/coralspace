import type { RunSummary } from "#/api";
import { Badge, type BadgeTone } from "#/components/ui/Badge";
import { REASONS, type ShownState, shownState, waitOf } from "#/lib/runs.ts";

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

/** A run's state, with why it failed or what it waits for beside it. */
export function RunState({ run }: { run: Pick<RunSummary, "state" | "cancelRequested" | "reason" | "waitsFor"> }) {
  const more = run.reason ? REASONS[run.reason] : waitOf(run);
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      <StateBadge run={run} />
      {more && <span className="text-muted text-sm">{more}</span>}
    </span>
  );
}
