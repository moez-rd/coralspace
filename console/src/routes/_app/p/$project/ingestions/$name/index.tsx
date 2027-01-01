import { createFileRoute } from "@tanstack/react-router";
import { TargetDetail } from "#/components/TargetDetail";

export const Route = createFileRoute("/_app/p/$project/ingestions/$name/")({
  component: IngestionPage,
});

function IngestionPage() {
  return <TargetDetail kind="ingestion" name={Route.useParams().name} />;
}
