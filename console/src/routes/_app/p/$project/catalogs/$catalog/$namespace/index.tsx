import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { ListPage } from "#/components/ListPage";
import { ObjectAccess } from "#/components/ObjectAccess";
import { ObjectNotFound } from "#/components/ObjectNotFound";
import { EmptyState } from "#/components/ui/EmptyState";
import { WriteMenu } from "#/components/WriteMenu";
import { tablesQuery } from "#/lib/api.ts";
import { ago, bytes, count } from "#/lib/format.ts";
import { useProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace/")({
  component: NamespaceRoute,
});

function NamespaceRoute() {
  const { catalog, namespace } = Route.useParams();
  // The key clears the filter and closes the dialog when the tree leads to another namespace.
  return <NamespacePage key={`${catalog}.${namespace}`} catalog={catalog} name={namespace} />;
}

function NamespacePage({ catalog, name: namespace }: { catalog: string; name: string }) {
  const project = useProject();
  const { data: tables } = useSuspenseQuery(tablesQuery(project.name, catalog, namespace));
  if (!tables) return <ObjectNotFound kind="Namespace" />;
  const params = { project: project.name };
  return (
    <ListPage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params },
        { label: "Catalogs", to: "/p/$project/catalogs", params },
        { label: catalog, to: "/p/$project/catalogs/$catalog", params: { ...params, catalog } },
        { label: namespace },
      ]}
      title={`${catalog}.${namespace}`}
      action={
        <>
          <WriteMenu kind="transformation" catalog={catalog} namespace={namespace} />
          <WriteMenu kind="ingestion" catalog={catalog} namespace={namespace} />
        </>
      }
      noun={["table", "tables"]}
      rows={tables}
      rowKey={(table) => table.name}
      filterText={(table) => table.name}
      columns={[
        {
          header: "Table",
          sortValue: (table) => table.name,
          cell: ({ name }) => (
            <Link
              to="/p/$project/catalogs/$catalog/$namespace/$table"
              params={{ ...params, catalog, namespace, table: name }}
            >
              {name}
            </Link>
          ),
        },
        {
          header: "Rows",
          sortValue: ({ current }) => current?.rows,
          cell: ({ current }) => (current ? count(current.rows) : count(0)),
        },
        {
          header: "Size",
          sortValue: ({ current }) => current?.bytes,
          cell: ({ current }) => (current ? bytes(current.bytes) : bytes(0)),
        },
        {
          header: "Last written",
          sortValue: ({ current }) => current && Date.parse(current.writtenAt),
          cell: ({ current }) =>
            current ? <time dateTime={current.writtenAt}>{ago(current.writtenAt)}</time> : "never",
        },
      ]}
      empty={
        <EmptyState title="No tables you may read">
          A client that writes to the namespace makes them. A grant on a table shows it to you.
        </EmptyState>
      }
    >
      <section className="flex flex-col gap-3">
        <h2 className="m-0">Access</h2>
        <ObjectAccess object={`${catalog}.${namespace}`} />
      </section>
    </ListPage>
  );
}
