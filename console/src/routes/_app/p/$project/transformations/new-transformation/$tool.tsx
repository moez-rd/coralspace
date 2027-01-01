import { createFileRoute } from "@tanstack/react-router";
import { NewTarget } from "#/components/TargetForm";
import { loadTargetForm } from "#/lib/project.ts";
import { destinationOf } from "#/lib/targets.ts";

export const Route = createFileRoute("/_app/p/$project/transformations/new-transformation/$tool")({
  validateSearch: destinationOf,
  loader: ({ context, params }) => loadTargetForm(context.queryClient, params.project),
  component: NewTransformation,
});

function NewTransformation() {
  return <NewTarget kind="transformation" tool={Route.useParams().tool} destination={Route.useSearch()} />;
}
