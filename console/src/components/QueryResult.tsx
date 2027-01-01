import { memo } from "react";
import type { SqlResult } from "#/api";
import { Icon } from "#/components/Icon";
import { Button } from "#/components/ui/Button";
import { DataGrid } from "#/components/ui/DataGrid";
import { count, plural, preciseDuration } from "#/lib/format.ts";
import { downloadCsv } from "#/lib/results.ts";

/** It is drawn once for each result, and not with each letter typed in the editor. */
export const QueryResult = memo(function QueryResult({ result }: { result: SqlResult }) {
  const { columns, rows, limitReached, durationMs } = result;
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-3 px-4 py-2 text-sm">
        <span role="status" className="font-semibold">
          {plural(rows.length, "row")}
        </span>
        <span className="text-muted">took {preciseDuration(durationMs)}</span>
        {limitReached && (
          <span role="status" className="rounded-sm bg-warn-bg px-2 py-0.5 text-warn">
            {limitReached === "rows"
              ? `More rows exist past the row limit of ${count(rows.length)}.`
              : "Stopped at 64 MB: more rows exist. Select fewer columns or rows."}
          </span>
        )}
        <Button
          type="button"
          variant="quiet"
          size="sm"
          className="ml-auto"
          disabled={rows.length === 0}
          onClick={() => downloadCsv(result)}
        >
          <Icon name="download" />
          Download CSV
        </Button>
      </div>
      <DataGrid columns={columns} rows={rows} label="Query results" className="min-h-0 flex-1 border-border border-t" />
    </div>
  );
});
