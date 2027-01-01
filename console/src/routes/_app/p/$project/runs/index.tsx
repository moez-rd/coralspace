import { useSuspenseInfiniteQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { ListPage } from "#/components/ListPage";
import { NoRuns, OlderRuns, useRunColumns } from "#/components/RunTable";
import { runsQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";
import { REASONS, shownState, waitOf } from "#/lib/runs.ts";

export const Route = createFileRoute("/_app/p/$project/runs/")({
  loader: ({ context, params }) => context.queryClient.fetchInfiniteQuery(runsQuery(params.project)),
  component: Runs,
});

function Runs() {
  const project = useProject();
  const runs = useSuspenseInfiniteQuery(runsQuery(project.name));
  const columns = useRunColumns();
  return (
    <ListPage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params: { project: project.name } },
        { label: "Runs" },
      ]}
      title="Runs"
      noun={["run", "runs"]}
      rows={runs.data.pages.flat()}
      rowKey={({ number }) => String(number)}
      filterText={(run) =>
        [
          `#${run.number}`,
          run.target.name,
          shownState(run),
          run.reason && REASONS[run.reason],
          waitOf(run),
          run.startedBy,
        ].join("\n")
      }
      columns={[columns.run, columns.of, columns.state, columns.startedBy, columns.created, columns.took]}
      empty={<NoRuns />}
      below={<OlderRuns {...runs} />}
    />
  );
}
