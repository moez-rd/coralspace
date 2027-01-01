import { createFileRoute } from "@tanstack/react-router";
import { EditTarget } from "#/components/TargetForm";
import { loadTargetForm } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/ingestions/$name/edit")({
  loader: ({ context, params }) => loadTargetForm(context.queryClient, params.project),
  component: EditIngestion,
});

function EditIngestion() {
  return <EditTarget kind="ingestion" name={Route.useParams().name} />;
}
