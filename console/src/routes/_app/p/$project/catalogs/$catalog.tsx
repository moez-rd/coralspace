import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { deleteCatalog } from "#/api";
import { CatalogAccess } from "#/components/CatalogAccess";
import { DeleteDialog } from "#/components/DeleteDialog";
import { Icon } from "#/components/Icon";
import { PageHeader } from "#/components/PageHeader";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "#/components/ui/Menu";
import { catalogsQuery, grantsQuery, membersQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { loadServiceAccounts, useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog")({
  loader: ({ context: { queryClient }, params: { project } }) =>
    Promise.all([
      queryClient.fetchQuery(grantsQuery(project)),
      queryClient.fetchQuery(membersQuery(project)),
      loadServiceAccounts(queryClient, project),
    ]),
  component: CatalogRoute,
});

function CatalogRoute() {
  const { catalog } = Route.useParams();
  // The key closes the dialog when the tree leads to another catalog.
  return <CatalogPage key={catalog} name={catalog} />;
}

function CatalogPage({ name }: { name: string }) {
  const project = useProject();
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  const catalog = catalogs.find((one) => one.name === name);
  const navigate = useNavigate();
  const [deleting, setDeleting] = useState(false);
  const remove = useProjectChange(
    () => deleteCatalog({ path: { project: project.name, catalog: name } }),
    () => {
      toast.add({ title: `Deleted ${name}.` });
      void navigate({ to: "/p/$project/catalogs", params: { project: project.name } });
    },
  );
  if (!catalog) {
    // Just deleted here: the list opens in a moment.
    if (remove.isPending || remove.isSuccess) return null;
    return (
      <div className="px-8 pt-10">
        <EmptyState title="Catalog not found">
          It may have been deleted, or you may not have access to it: both look the same.
        </EmptyState>
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-5 px-8 pt-6 pb-12">
      <div className="flex flex-col gap-1">
        <PageHeader
          breadcrumb={[
            { label: project.displayName, to: "/p/$project", params: { project: project.name } },
            { label: "Catalogs", to: "/p/$project/catalogs", params: { project: project.name } },
            { label: catalog.name },
          ]}
          title={catalog.name}
          actions={
            project.role === "owner" && (
              <Menu>
                <MenuTrigger render={<Button type="button" variant="quiet" iconOnly aria-label="More actions" />}>
                  <Icon name="more" />
                </MenuTrigger>
                <MenuContent align="end">
                  <MenuItem className="text-danger data-[highlighted]:text-danger" onClick={() => setDeleting(true)}>
                    <Icon name="delete" />
                    Delete catalog
                  </MenuItem>
                </MenuContent>
              </Menu>
            )
          }
        />
        <p className="m-0 text-muted">
          Created <time dateTime={catalog.createdAt}>{when(catalog.createdAt)}</time>
        </p>
      </div>
      <EmptyState title="This catalog is empty">A catalog holds namespaces, and they hold tables.</EmptyState>
      <CatalogAccess catalog={catalog.name} />
      {deleting && (
        <DeleteDialog
          kind="catalog"
          name={catalog.name}
          title={`Delete ${catalog.name}?`}
          isPending={remove.isPending}
          error={remove.error}
          onDelete={remove.mutate}
          onClose={() => setDeleting(false)}
        >
          Nothing brings it back. Grants on it go too. The name can be used again.
        </DeleteDialog>
      )}
    </div>
  );
}
