import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { Icon } from "#/components/Icon";
import { ListPage } from "#/components/ListPage";
import { loadUses, UseLink, useUses } from "#/components/UsedBy";
import { Badge } from "#/components/ui/Badge";
import { EmptyState } from "#/components/ui/EmptyState";
import { connectionsQuery } from "#/lib/api.ts";
import { addressOf } from "#/lib/connections.ts";
import { when } from "#/lib/format.ts";
import { useProject } from "#/lib/project.ts";
import { buttonStyles } from "#/lib/styles";

export const Route = createFileRoute("/_app/p/$project/connections/")({
  loader: ({ context: { queryClient }, params: { project } }) =>
    Promise.all([queryClient.fetchQuery(connectionsQuery(project)), loadUses(queryClient, project)]),
  component: ConnectionList,
});

function ConnectionList() {
  const project = useProject();
  const { data: connections } = useSuspenseQuery(connectionsQuery(project.name));
  const usesOf = useUses();
  const add = project.role === "owner" && (
    <Link
      to="/p/$project/connections/new-connection"
      params={{ project: project.name }}
      className={buttonStyles("primary")}
    >
      <Icon name="plus" />
      Add connection
    </Link>
  );
  return (
    <ListPage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params: { project: project.name } },
        { label: "Connections" },
      ]}
      title="Connections"
      action={connections.length > 0 && add}
      noun={["connection", "connections"]}
      rows={connections}
      rowKey={(connection) => connection.name}
      filterText={(connection) => [connection.name, connection.kind, addressOf(connection)].join("\n")}
      columns={[
        {
          header: "Name",
          sortValue: (connection) => connection.name,
          cell: ({ name }) => (
            <Link to="/p/$project/connections/$connection" params={{ project: project.name, connection: name }}>
              {name}
            </Link>
          ),
        },
        {
          header: "Kind",
          sortValue: (connection) => connection.kind,
          cell: ({ kind }) => <Badge tone="neutral">{kind}</Badge>,
        },
        { header: "Address", sortValue: addressOf, cell: addressOf },
        {
          header: "Used by",
          cell: ({ name }) => {
            const uses = usesOf(name);
            if (uses.length === 0) return <span className="text-muted">nothing</span>;
            return (
              <span className="flex flex-wrap gap-x-3">
                {uses.map((use) => (
                  <UseLink key={use.name} use={use} />
                ))}
              </span>
            );
          },
        },
        {
          header: "Changed",
          sortValue: (connection) => Date.parse(connection.changedAt),
          cell: ({ changedAt }) => <time dateTime={changedAt}>{when(changedAt)}</time>,
        },
      ]}
      empty={
        <EmptyState title="No connections" action={add}>
          A connection leads to a database to load from, or to a Git repository with dbt models.
        </EmptyState>
      }
    />
  );
}
