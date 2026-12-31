import { createFileRoute, Outlet } from "@tanstack/react-router";
import { Fragment } from "react";
import { EmptyState } from "#/components/ui/EmptyState";
import { useCurrentProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project")({
  component: ProjectLayout,
});

function ProjectLayout() {
  const project = useCurrentProject();
  if (!project) {
    return (
      <div className="px-8 pt-10">
        <EmptyState title="Project not found">
          It may have been deleted, or you may not be a member of it: both look the same.
        </EmptyState>
      </div>
    );
  }
  return (
    // The key starts each page anew in another project. Otherwise a half-filled form would move there too.
    <Fragment key={project.name}>
      <Outlet />
    </Fragment>
  );
}
