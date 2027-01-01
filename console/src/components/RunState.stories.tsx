import preview from "#.storybook/preview";
import { RunState } from "./RunState";

const meta = preview.meta({ title: "Components/RunState", component: RunState });

export const Queued = meta.story({ args: { run: { state: "queued", cancelRequested: false } } });
export const QueuedForMemory = meta.story({
  args: { run: { state: "queued", cancelRequested: false, waitsFor: { for: "memory" } } },
});
export const QueuedForARun = meta.story({
  args: { run: { state: "queued", cancelRequested: false, waitsFor: { for: "run", run: 12 } } },
});
export const Running = meta.story({ args: { run: { state: "running", cancelRequested: false } } });
export const Cancelling = meta.story({ args: { run: { state: "running", cancelRequested: true } } });
export const Succeeded = meta.story({ args: { run: { state: "succeeded", cancelRequested: false } } });
export const Failed = meta.story({
  args: { run: { state: "failed", cancelRequested: false, reason: "out_of_memory" } },
});
export const Cancelled = meta.story({ args: { run: { state: "cancelled", cancelRequested: true } } });
