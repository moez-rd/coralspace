import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import type { Catalog, Project } from "#/api";
import { Icon } from "#/components/Icon";
import { PageHeader } from "#/components/PageHeader";
import { NoRuns, RunTable, useRunColumns } from "#/components/RunTable";
import { SetupChecklist } from "#/components/SetupChecklist";
import { EmptyState } from "#/components/ui/EmptyState";
import {
  catalogsQuery,
  connectionsQuery,
  membersQuery,
  recentRunsQuery,
  serviceAccountsQuery,
  targetsQuery,
} from "#/lib/api.ts";
import { ago, when } from "#/lib/format.ts";
import { loadServiceAccounts, useMe, useProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/")({
  loader: ({ context: { queryClient }, params: { project } }) =>
    Promise.all([
      queryClient.fetchQuery(catalogsQuery(project)),
      queryClient.fetchQuery(connectionsQuery(project)),
      queryClient.fetchQuery(targetsQuery(project, "ingestion")),
      queryClient.fetchQuery(targetsQuery(project, "transformation")),
      queryClient.fetchQuery(membersQuery(project)),
      queryClient.fetchQuery(recentRunsQuery(project)),
      loadServiceAccounts(queryClient, project),
    ]),
  component: Overview,
});

function Overview() {
  const me = useMe();
  const project = useProject();
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  const { data: runs } = useSuspenseQuery(recentRunsQuery(project.name));
  const columns = useRunColumns();
  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-8 px-8 pt-18 pb-12">
      <PageHeader
        breadcrumb={[{ label: "Overview" }]}
        title={`Welcome, ${me.name}`}
        summary={
          catalogs.length === 0
            ? `${project.displayName} is still empty.`
            : `The state of ${project.displayName} at a glance.`
        }
      />
      {project.role === "owner" && runs.length === 0 && <Setup project={project} hasCatalog={catalogs.length > 0} />}
      {project.role !== "owner" && catalogs.length === 0 && <BeingSetUp project={project.name} />}
      <Catalogs project={project} catalogs={catalogs} />
      <section className="flex min-w-0 flex-col gap-3">
        <div className="flex items-center justify-between">
          <h2 className="m-0">Recent runs</h2>
          {runs.length > 0 && (
            <Link to="/p/$project/runs" params={{ project: project.name }}>
              All runs
            </Link>
          )}
        </div>
        {runs.length === 0 ? (
          <NoRuns />
        ) : (
          <RunTable
            runs={runs}
            columns={[
              columns.run,
              columns.of,
              columns.state,
              { header: "Started", cell: ({ createdAt }) => <time dateTime={createdAt}>{ago(createdAt)}</time> },
              columns.took,
            ]}
          />
        )}
      </section>
    </div>
  );
}

function BeingSetUp({ project }: { project: string }) {
  const { data: members } = useSuspenseQuery(membersQuery(project));
  const owners = members.filter(({ role }) => role === "owner").map(({ name }) => name);
  return (
    <section className="flex flex-col gap-1 rounded-lg border border-border bg-surface p-5">
      <h2 className="m-0">This project is being set up</h2>
      <p className="m-0 text-muted">
        Its owners ({owners.join(", ")}) add catalogs, connections and ingestions. Once they give you a grant, its
        tables show under Catalogs and in SQL.
      </p>
    </section>
  );
}

function Setup({ project, hasCatalog }: { project: Project; hasCatalog: boolean }) {
  const { data: connections } = useSuspenseQuery(connectionsQuery(project.name));
  const { data: accounts } = useSuspenseQuery(serviceAccountsQuery(project.name));
  const { data: ingestions } = useSuspenseQuery(targetsQuery(project.name, "ingestion"));
  const { data: transformations } = useSuspenseQuery(targetsQuery(project.name, "transformation"));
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
          title: "Add a connection",
          hint: "A PostgreSQL database to load from, or a Git repository with dbt models.",
          done: connections.length > 0,
          to: "/p/$project/connections/new-connection",
        },
        {
          title: "Create a service account",
          hint: "Runs act as one; clients outside sign in with one.",
          done: accounts.length > 0,
          to: "/p/$project/access/service-accounts",
        },
        {
          title: "Create an ingestion",
          hint: "Copies tables from a connection into a namespace.",
          done: ingestions.length > 0,
          to: "/p/$project/ingestions/new-ingestion",
        },
        {
          title: "Create a transformation",
          hint: "Builds tables from dbt models in git.",
          done: transformations.length > 0,
          to: "/p/$project/transformations/new-transformation",
        },
        {
          title: "Query a table",
          hint: "In SQL, once a run has written one.",
          // The list goes with the first run, and only then is there a table.
          done: false,
          to: "/p/$project/sql",
        },
      ]}
    />
  );
}

function Catalogs({ project, catalogs }: { project: Project; catalogs: Catalog[] }) {
  return (
    <section className="flex min-w-0 flex-col gap-3">
      <div className="flex items-center justify-between">
        <h2 className="m-0">Catalogs</h2>
        <Link to="/p/$project/catalogs" params={{ project: project.name }}>
          All catalogs
        </Link>
      </div>
      {catalogs.length === 0 && (
        <EmptyState title={project.role === "owner" ? "No catalog yet" : "No catalog you may read"} className="mb-0">
          {project.role === "owner" ? "A catalog is where tables live." : "An owner gives grants."}
        </EmptyState>
      )}
      <ul className="m-0 flex list-none flex-col gap-2 p-0 empty:hidden">
        {catalogs.slice(0, 4).map((catalog) => (
          <li key={catalog.name}>
            <Link
              to="/p/$project/catalogs/$catalog"
              params={{ project: project.name, catalog: catalog.name }}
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
