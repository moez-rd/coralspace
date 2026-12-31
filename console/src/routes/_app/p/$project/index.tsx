import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import type { Catalog, Project } from "#/api";
import { Icon } from "#/components/Icon";
import { PageHeader } from "#/components/PageHeader";
import { SetupChecklist } from "#/components/SetupChecklist";
import { EmptyState } from "#/components/ui/EmptyState";
import { catalogsQuery, serviceAccountsQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { loadServiceAccounts, useProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/")({
  loader: ({ context: { queryClient }, params: { project } }) =>
    Promise.all([queryClient.fetchQuery(catalogsQuery(project)), loadServiceAccounts(queryClient, project)]),
  component: Overview,
});

function Overview() {
  const project = useProject();
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  return (
    <div className="flex max-w-6xl flex-col gap-5 px-8 pt-6 pb-12">
      <PageHeader breadcrumb={[{ label: "Overview" }]} title={project.displayName} />
      {project.role === "owner" && <Setup project={project} hasCatalog={catalogs.length > 0} />}
      {catalogs.length > 0 ? (
        <Catalogs project={project.name} catalogs={catalogs} />
      ) : (
        project.role !== "owner" && (
          <EmptyState title="Nothing to see yet">
            The project’s owners are still setting it up, or have not given you access to its data.
          </EmptyState>
        )
      )}
    </div>
  );
}

function Setup({ project, hasCatalog }: { project: Project; hasCatalog: boolean }) {
  const { data: accounts } = useSuspenseQuery(serviceAccountsQuery(project.name));
  return (
    <SetupChecklist
      project={project}
      steps={[
        {
          title: "Create a catalog",
          hint: "Where tables live.",
          done: hasCatalog,
          to: "/p/$project/catalogs/new-catalog",
        },
        {
          title: "Create a service account",
          hint: "Runs act as one; Spark signs in with one.",
          done: accounts.length > 0,
          to: "/p/$project/access/service-accounts",
        },
      ]}
    />
  );
}

function Catalogs({ project, catalogs }: { project: string; catalogs: Catalog[] }) {
  return (
    <section className="flex max-w-[22rem] flex-col gap-3">
      <div className="flex items-center justify-between">
        <h2 className="m-0">Catalogs</h2>
        <Link to="/p/$project/catalogs" params={{ project }}>
          All catalogs
        </Link>
      </div>
      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {catalogs.map((catalog) => (
          <li key={catalog.name}>
            <Link
              to="/p/$project/catalogs/$catalog"
              params={{ project, catalog: catalog.name }}
              className="flex items-center gap-3 rounded-lg border border-border bg-surface p-3 text-text hover:border-accent hover:no-underline focus-visible:outline-2 focus-visible:outline-accent focus-visible:outline-offset-2"
            >
              <span className="grid size-9 shrink-0 place-items-center rounded-md bg-info-bg text-info">
                <Icon name="database" />
              </span>
              <span className="flex min-w-0 flex-col">
                <span className="truncate font-semibold">{catalog.name}</span>
                <span className="text-muted text-sm">
                  Created <time dateTime={catalog.createdAt}>{when(catalog.createdAt)}</time>
                </span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
