import { createFileRoute } from "@tanstack/react-router";
import { NewTarget } from "#/components/TargetForm";
import { loadTargetForm } from "#/lib/project.ts";
import { destinationOf } from "#/lib/targets.ts";

export const Route = createFileRoute("/_app/p/$project/ingestions/new-ingestion/$tool")({
  validateSearch: destinationOf,
  loader: ({ context, params }) => loadTargetForm(context.queryClient, params.project),
  component: NewIngestion,
});

function NewIngestion() {
  return <NewTarget kind="ingestion" tool={Route.useParams().tool} destination={Route.useSearch()} />;
}
