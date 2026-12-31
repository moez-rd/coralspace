import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { ObjectAccess } from "#/components/ObjectAccess";
import { ObjectNotFound } from "#/components/ObjectNotFound";
import { PageHeader } from "#/components/PageHeader";
import { EmptyState } from "#/components/ui/EmptyState";
import { catalogsQuery, namespacesQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace")({
  component: NamespaceRoute,
});

function NamespaceRoute() {
  const project = useProject();
  const { catalog, namespace } = Route.useParams();
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  if (!catalogs.some(({ name }) => name === catalog)) return <ObjectNotFound kind="Namespace" />;
  // The key closes the dialog when the tree leads to another namespace.
  return <NamespacePage key={`${catalog}.${namespace}`} catalog={catalog} name={namespace} />;
}

function NamespacePage({ catalog, name }: { catalog: string; name: string }) {
  const project = useProject();
  const { data: namespaces } = useSuspenseQuery(namespacesQuery(project.name, catalog));
  if (!namespaces.some((one) => one.name === name)) return <ObjectNotFound kind="Namespace" />;
  return (
    <div className="flex flex-col gap-5 px-8 pt-6 pb-12">
      <PageHeader
        breadcrumb={[
          { label: project.displayName, to: "/p/$project", params: { project: project.name } },
          { label: "Catalogs", to: "/p/$project/catalogs", params: { project: project.name } },
          { label: catalog, to: "/p/$project/catalogs/$catalog", params: { project: project.name, catalog } },
          { label: name },
        ]}
        title={`${catalog}.${name}`}
      />
      <EmptyState title="No tables">A namespace holds tables.</EmptyState>
      <ObjectAccess object={`${catalog}.${name}`} />
    </div>
  );
}
