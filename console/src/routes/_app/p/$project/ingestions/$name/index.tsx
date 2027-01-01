import { createFileRoute } from "@tanstack/react-router";
import { TargetDetail } from "#/components/TargetDetail";
import { runsQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/ingestions/$name/")({
  loader: ({ context, params: { project, name } }) =>
    context.queryClient.fetchInfiniteQuery(runsQuery(project, { kind: "ingestion", name })),
  component: IngestionPage,
});

function IngestionPage() {
  const { name } = Route.useParams();
  // The key starts the page anew when a link leads to another one.
  return <TargetDetail key={name} kind="ingestion" name={name} />;
}
