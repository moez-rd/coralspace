import { createFileRoute } from "@tanstack/react-router";
import { TargetDetail } from "#/components/TargetDetail";
import { runsQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/transformations/$name/")({
  loader: ({ context, params: { project, name } }) =>
    context.queryClient.fetchInfiniteQuery(runsQuery(project, { kind: "transformation", name })),
  component: TransformationPage,
});

function TransformationPage() {
  const { name } = Route.useParams();
  // The key starts the page anew when a link leads to another one.
  return <TargetDetail key={name} kind="transformation" name={name} />;
}
