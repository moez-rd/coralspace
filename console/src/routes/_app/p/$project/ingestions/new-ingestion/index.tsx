import { createFileRoute } from "@tanstack/react-router";
import { TargetTools } from "#/components/TargetTools";
import { toolsQuery } from "#/lib/api.ts";
import { destinationOf } from "#/lib/targets.ts";

// No ingestion can have this address: a name takes no hyphen.
export const Route = createFileRoute("/_app/p/$project/ingestions/new-ingestion/")({
  validateSearch: destinationOf,
  loader: ({ context, params }) => context.queryClient.fetchQuery(toolsQuery(params.project)),
  component: IngestionTools,
});

function IngestionTools() {
  return <TargetTools kind="ingestion" destination={Route.useSearch()} />;
}
