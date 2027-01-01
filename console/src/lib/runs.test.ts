import { expect, test } from "bun:test";
import type { Run, RunSummary } from "#/api";
import { explain, fieldsOf, hangOf, REASONS, shownState, took, waitOf } from "#/lib/runs.ts";

test("a run that was cancelled shows as cancelling until it has stopped", () => {
  expect(shownState({ state: "running", cancelRequested: true })).toBe("cancelling");
  expect(shownState({ state: "cancelled", cancelRequested: true })).toBe("cancelled");
  expect(shownState({ state: "succeeded", cancelRequested: true })).toBe("succeeded");
  expect(shownState({ state: "queued", cancelRequested: false })).toBe("queued");
});

const failed = (reason: RunSummary["reason"], more: Partial<Run> = {}) =>
  explain({ reason, memory: "2 GiB", timeLimit: "1h", ...more } as Run);

test("a failure says what to do about it", () => {
  expect(failed("out_of_memory")).toContain("2 GiB");
  expect(failed("time_limit")).toContain("1h");
  expect(failed("not_started")).toContain("ask whoever operates the platform");
  expect(failed("tool_error", { exitCode: 3 })).toBe("The tool failed with exit code 3.");
  expect(failed("tool_error", { exitCode: 0 })).toBe("The tool failed.");
});

test("what stops a run on the platform's side reads the same, whatever it was", () => {
  expect(REASONS.lost).toBe(REASONS.interrupted);
  expect(failed("lost")).toBe(failed("interrupted"));
});

test("a queued run says what it waits for, if it cannot start yet", () => {
  expect(waitOf({ waitsFor: { for: "run", run: 12 } })).toBe("waits for run #12");
  expect(waitOf({ waitsFor: { for: "memory" } })).toBe("waits for memory");
  expect(waitOf({})).toBeUndefined();
});

test("how long a run took counts from its start, and up to now while it goes on", () => {
  const now = new Date("2027-01-01T10:02:05Z");
  expect(took({ startedAt: "2027-01-01T10:00:00Z", endedAt: "2027-01-01T10:00:42Z" }, now)).toBe("42 s");
  expect(took({ startedAt: "2027-01-01T10:00:00Z" }, now)).toBe("2 min 5 s");
  expect(took({}, now)).toBe("—");
});

test("an event shows its fields without its name", () => {
  const event = { event: "load", table: "orders", rows: 21, keys: ["id"] };
  expect(fieldsOf({ at: "2027-01-01T10:00:00Z", event })).toBe('table=orders  rows=21  keys=["id"]');
});

test("a long log line hangs past its time and level, or its indent", () => {
  expect(hangOf("2027-01-01T10:00:00Z INFO loading orders")).toBe("2027-01-01T10:00:00Z INFO ".length);
  expect(hangOf('    File "main.py"')).toBe(6);
  expect(hangOf("")).toBe(2);
});
