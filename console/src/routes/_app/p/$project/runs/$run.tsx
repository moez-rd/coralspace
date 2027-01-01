import { createFileRoute } from "@tanstack/react-router";
import { RunDetail } from "#/components/RunDetail";
import { connectionsQuery, runQuery, toolsQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/runs/$run")({
  loader: ({ context: { queryClient }, params: { project, run } }) =>
    Promise.all([
      queryClient.fetchQuery(runQuery(project, Number(run))),
      queryClient.fetchQuery(toolsQuery(project)),
      queryClient.fetchQuery(connectionsQuery(project)),
    ]),
  component: RunPage,
});

function RunPage() {
  const { run } = Route.useParams();
  // The key starts the page anew for the run that Run again leads to.
  return <RunDetail key={run} number={Number(run)} />;
}
