import { createFileRoute } from "@tanstack/react-router";
import { EditTarget } from "#/components/TargetForm";
import { loadTargetForm } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/transformations/$name/edit")({
  loader: ({ context, params }) => loadTargetForm(context.queryClient, params.project),
  component: EditTransformation,
});

function EditTransformation() {
  return <EditTarget kind="transformation" name={Route.useParams().name} />;
}
