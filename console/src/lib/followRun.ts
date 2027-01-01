import { followRun, getRun, type RunUpdate } from "#/api";
import { ApiError } from "#/lib/api.ts";
import { isActive } from "#/lib/runs.ts";

const FIRST_WAIT = 1_000;
const LONGEST_WAIT = 30_000;

/**
 * Reads a run with its events and log, and what is new, until the run has ended. A lost connection is made again and goes
 * on where it was. Rejects once the user may not read the run any more.
 */
export async function followToTheEnd(
  path: { project: string; run: number },
  signal: AbortSignal,
  onUpdate: (update: RunUpdate) => void,
  firstWait = FIRST_WAIT,
) {
  let last: string | undefined;
  let ended = false;
  let wait = firstWait;
  while (!signal.aborted) {
    let broken = false;
    const { stream } = await followRun({
      path,
      signal,
      headers: last === undefined ? {} : { "Last-Event-ID": last },
      onSseEvent: ({ id }) => {
        last = id;
      },
      onSseError: () => {
        broken = true;
      },
      // The client would not connect again after a stream that serve ends because it stops.
      sseMaxRetryAttempts: 1,
    });
    for await (const update of stream) {
      if (signal.aborted) return;
      wait = firstWait;
      if (update.run) ended = !isActive(update.run);
      onUpdate(update);
    }
    if (ended && !broken) return;
    await new Promise((resolve) => setTimeout(resolve, wait));
    wait = Math.min(wait * 2, LONGEST_WAIT);
    if (!signal.aborted) await mustBeReadable(path);
  }
}

/** A stream that is refused does not say why. This answer does. */
async function mustBeReadable(path: { project: string; run: number }) {
  try {
    await getRun({ path });
  } catch (error) {
    if (error instanceof ApiError && error.status < 500) throw error;
  }
}
