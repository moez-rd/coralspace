import { createFileRoute } from "@tanstack/react-router";
import { TargetList } from "#/components/TargetList";
import { targetsQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/transformations/")({
  loader: ({ context, params }) => context.queryClient.fetchQuery(targetsQuery(params.project, "transformation")),
  component: () => <TargetList kind="transformation" />,
});
