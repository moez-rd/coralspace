import preview from "#.storybook/preview";
import { QueryResult } from "./QueryResult";

const meta = preview.meta({
  title: "Components/QueryResult",
  component: QueryResult,
  decorators: [
    (Story) => (
      <div className="flex h-[24rem] flex-col border border-border">
        <Story />
      </div>
    ),
  ],
  args: {
    result: {
      columns: [
        { name: "id", type: "BIGINT" },
        { name: "amount", type: "DECIMAL(12,2)" },
        { name: "ordered_at", type: "TIMESTAMP WITH TIME ZONE" },
      ],
      rows: [
        [1001, "20.50", "2026-12-30 08:00:00+00:00"],
        ["9007199254740993", "0.00", "2026-12-30 09:30:00.25+00:00"],
        [1003, null, null],
      ],
      durationMs: 420,
    },
  },
});

export const Whole = meta.story({});
export const RowLimit = meta.story({
  args: { result: { ...meta.input.args.result, limitReached: "rows" } },
});
export const SizeLimit = meta.story({
  args: { result: { ...meta.input.args.result, limitReached: "bytes" } },
});
export const NoRows = meta.story({ args: { result: { ...meta.input.args.result, rows: [] } } });
