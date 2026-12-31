import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "#/components/PageHeader";
import { SetupChecklist } from "#/components/SetupChecklist";
import { EmptyState } from "#/components/ui/EmptyState";
import { useProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/")({
  component: Overview,
});

function Overview() {
  const project = useProject();
  return (
    <div className="flex max-w-6xl flex-col gap-5 px-8 pt-6 pb-12">
      <PageHeader breadcrumb={[{ label: "Overview" }]} title={project.displayName} />
      {project.role === "owner" ? (
        <SetupChecklist project={project} steps={[]} />
      ) : (
        <EmptyState title="This project is empty">Its owners are still setting it up.</EmptyState>
      )}
    </div>
  );
}
