import { Link } from "@tanstack/react-router";
import type { RunSummary } from "#/api";
import type { ListColumn } from "#/components/ListPage";
import { RunState } from "#/components/RunState";
import { TargetLink } from "#/components/TargetLink";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import {
  Table,
  TableBody,
  TableCell,
  TableColumnHeader,
  TableHead,
  TableRow,
  TableRowHeader,
} from "#/components/ui/Table";
import { when } from "#/lib/format.ts";
import { useProject } from "#/lib/project.ts";
import { shownState, took } from "#/lib/runs.ts";

type RunColumn = ListColumn<RunSummary>;

export function useRunColumns() {
  const { name: project } = useProject();
  return {
    run: {
      header: "Run",
      sortValue: ({ number }) => number,
      cell: ({ number }) => (
        <Link to="/p/$project/runs/$run" params={{ project, run: String(number) }}>
          #{number}
        </Link>
      ),
    },
    of: {
      header: "Of",
      sortValue: ({ target }) => target.name,
      cell: ({ target }) => <TargetLink {...target} />,
    },
    state: { header: "State", sortValue: shownState, cell: (run) => <RunState run={run} /> },
    startedBy: { header: "Started by", sortValue: ({ startedBy }) => startedBy, cell: ({ startedBy }) => startedBy },
    created: {
      header: "Created",
      sortValue: ({ createdAt }) => Date.parse(createdAt),
      cell: ({ createdAt }) => <time dateTime={createdAt}>{when(createdAt)}</time>,
    },
    took: { header: "Took", cell: (run) => took(run) },
  } satisfies Record<string, RunColumn>;
}

/** Runs under a heading of a page. The first column names the row. */
export function RunTable({ runs, columns }: { runs: RunSummary[]; columns: RunColumn[] }) {
  return (
    <Table>
      <TableHead>
        <TableRow>
          {columns.map(({ header }) => (
            <TableColumnHeader key={header}>{header}</TableColumnHeader>
          ))}
        </TableRow>
      </TableHead>
      <TableBody>
        {runs.map((run) => (
          <TableRow key={run.number}>
            {columns.map(({ header, cell }, index) =>
              index === 0 ? (
                <TableRowHeader key={header}>{cell(run)}</TableRowHeader>
              ) : (
                <TableCell key={header}>{cell(run)}</TableCell>
              ),
            )}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

export function NoRuns() {
  return (
    <EmptyState title="No runs yet" className="mb-0">
      A run starts with Run now on an ingestion or a transformation.
    </EmptyState>
  );
}

export function OlderRuns({
  hasNextPage,
  isFetchingNextPage,
  fetchNextPage,
}: {
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  fetchNextPage: () => unknown;
}) {
  return (
    hasNextPage && (
      <Button
        type="button"
        variant="quiet"
        className="self-start"
        disabled={isFetchingNextPage}
        onClick={() => void fetchNextPage()}
      >
        {isFetchingNextPage ? "Loading…" : "Show older runs"}
      </Button>
    )
  );
}
