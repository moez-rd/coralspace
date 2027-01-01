import { ApiError } from "#/lib/api.ts";
import preview from "#.storybook/preview";
import { QueryFailure } from "./QueryFailure";

const meta = preview.meta({
  title: "Components/QueryFailure",
  component: QueryFailure,
  args: {
    error: new ApiError(
      400,
      'Binder Error: Referenced column "amout" not found in FROM clause!\nCandidate bindings: "amount"\n\nLINE 1: SELECT amout FROM lake.raw.orders\n               ^',
    ),
  },
});

export const Fault = meta.story({});
export const Refused = meta.story({ args: { error: new ApiError(403, "Only one SELECT is allowed.") } });
export const Busy = meta.story({
  args: { error: new ApiError(503, "Every place for a query is taken; try again soon.") },
});
export const TimeLimit = meta.story({
  args: { error: new ApiError(504, "The query took longer than its time limit of 2m0s.") },
});
