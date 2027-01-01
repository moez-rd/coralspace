import { createFileRoute } from "@tanstack/react-router";
import { TargetTools } from "#/components/TargetTools";
import { toolsQuery } from "#/lib/api.ts";
import { destinationOf } from "#/lib/targets.ts";

// No transformation can have this address: a name takes no hyphen.
export const Route = createFileRoute("/_app/p/$project/transformations/new-transformation/")({
  validateSearch: destinationOf,
  loader: ({ context, params }) => context.queryClient.fetchQuery(toolsQuery(params.project)),
  component: TransformationTools,
});

function TransformationTools() {
  return <TargetTools kind="transformation" destination={Route.useSearch()} />;
}
