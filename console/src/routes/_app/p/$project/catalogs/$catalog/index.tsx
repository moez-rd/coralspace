import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { deleteCatalog, type Namespace } from "#/api";
import { DeleteDialog } from "#/components/DeleteDialog";
import { Icon } from "#/components/Icon";
import { ObjectAccess } from "#/components/ObjectAccess";
import { ObjectNotFound } from "#/components/ObjectNotFound";
import { PageHeader } from "#/components/PageHeader";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "#/components/ui/Menu";
import { Table, TableBody, TableColumnHeader, TableHead, TableRow, TableRowHeader } from "#/components/ui/Table";
import { catalogsQuery, namespacesQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/")({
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
  const { data: namespaces } = useSuspenseQuery(namespacesQuery(project.name, name));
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
  if (!catalog || !namespaces) {
    // Just deleted here: the list opens in a moment.
    if (remove.isPending || remove.isSuccess) return null;
    return <ObjectNotFound kind="Catalog" />;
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
      <Namespaces catalog={catalog.name} namespaces={namespaces} />
      <section className="flex flex-col gap-3">
        <h2 className="m-0">Access</h2>
        <ObjectAccess object={catalog.name} />
      </section>
      {deleting && (
        <DeleteDialog
          submit="Delete catalog"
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

function Namespaces({ catalog, namespaces }: { catalog: string; namespaces: Namespace[] }) {
  const project = useProject();
  if (namespaces.length === 0) {
    return (
      <EmptyState title="No namespaces">
        {project.role === "owner"
          ? "A namespace holds tables. The first client that writes to it makes it."
          : "You see a namespace once an owner gives you access to it."}
      </EmptyState>
    );
  }
  return (
    <Table>
      <TableHead>
        <TableRow>
          <TableColumnHeader>Namespace</TableColumnHeader>
        </TableRow>
      </TableHead>
      <TableBody>
        {namespaces.map(({ name }) => (
          <TableRow key={name}>
            <TableRowHeader>
              <Link
                to="/p/$project/catalogs/$catalog/$namespace"
                params={{ project: project.name, catalog, namespace: name }}
              >
                {name}
              </Link>
            </TableRowHeader>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
