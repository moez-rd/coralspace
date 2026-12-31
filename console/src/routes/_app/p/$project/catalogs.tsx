import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Outlet } from "@tanstack/react-router";
import { CatalogPanel } from "#/components/CatalogPanel";
import { catalogsQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs")({
  loader: ({ context, params }) => context.queryClient.fetchQuery(catalogsQuery(params.project)),
  component: Catalogs,
});

function Catalogs() {
  const project = useProject();
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  return (
    <div className="flex min-h-dvh">
      <CatalogPanel project={project} catalogs={catalogs} />
      <div className="min-w-0 flex-1">
        <Outlet />
      </div>
    </div>
  );
}
