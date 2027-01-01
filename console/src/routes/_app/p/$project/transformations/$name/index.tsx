import { createFileRoute } from "@tanstack/react-router";
import { TargetDetail } from "#/components/TargetDetail";

export const Route = createFileRoute("/_app/p/$project/transformations/$name/")({
  component: TransformationPage,
});

function TransformationPage() {
  return <TargetDetail kind="transformation" name={Route.useParams().name} />;
}
