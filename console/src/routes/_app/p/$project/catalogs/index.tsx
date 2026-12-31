import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { Icon } from "#/components/Icon";
import { ListPage } from "#/components/ListPage";
import { EmptyState } from "#/components/ui/EmptyState";
import { catalogsQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { useProject } from "#/lib/project.ts";
import { buttonStyles } from "#/lib/styles";

export const Route = createFileRoute("/_app/p/$project/catalogs/")({
  component: CatalogList,
});

function CatalogList() {
  const project = useProject();
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  const create = project.role === "owner" && (
    <Link to="/p/$project/catalogs/new-catalog" params={{ project: project.name }} className={buttonStyles("primary")}>
      <Icon name="plus" />
      Create catalog
    </Link>
  );
  return (
    <ListPage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params: { project: project.name } },
        { label: "Catalogs" },
      ]}
      title="Catalogs"
      action={catalogs.length > 0 && create}
      noun={["catalog", "catalogs"]}
      rows={catalogs}
      rowKey={(catalog) => catalog.name}
      filterText={(catalog) => catalog.name}
      columns={[
        {
          header: "Name",
          sortValue: (catalog) => catalog.name,
          cell: (catalog) => (
            <Link to="/p/$project/catalogs/$catalog" params={{ project: project.name, catalog: catalog.name }}>
              {catalog.name}
            </Link>
          ),
        },
        {
          header: "Created",
          sortValue: (catalog) => Date.parse(catalog.createdAt),
          cell: (catalog) => <time dateTime={catalog.createdAt}>{when(catalog.createdAt)}</time>,
        },
      ]}
      empty={
        <EmptyState title="No catalogs" action={create}>
          {project.role === "owner"
            ? "A catalog holds namespaces and tables."
            : "You see a catalog once an owner gives you access to it."}
        </EmptyState>
      }
    />
  );
}
