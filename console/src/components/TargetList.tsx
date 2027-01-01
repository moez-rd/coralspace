import { useSuspenseQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Icon } from "#/components/Icon";
import { ListPage } from "#/components/ListPage";
import { EmptyState } from "#/components/ui/EmptyState";
import { targetsQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";
import { buttonStyles } from "#/lib/styles";
import { TARGETS, type Target, type TargetKind } from "#/lib/targets.ts";

const into = ({ catalog, namespace }: Target) => `${catalog}.${namespace}`;

export function TargetList({ kind }: { kind: TargetKind }) {
  const project = useProject();
  const { data: targets } = useSuspenseQuery(targetsQuery(project.name, kind));
  const { many, source, page, tools } = TARGETS[kind];
  const params = { project: project.name };
  const create = project.role === "owner" && (
    <Link to={tools} params={params} className={buttonStyles("primary")}>
      <Icon name="plus" />
      Create {kind}
    </Link>
  );
  return (
    <ListPage
      breadcrumb={[{ label: project.displayName, to: "/p/$project", params }, { label: many }]}
      title={many}
      action={targets.length > 0 && create}
      noun={[kind, `${kind}s`]}
      rows={targets}
      rowKey={({ name }) => name}
      filterText={(target) => [target.name, target.tool, target.connection, into(target), target.runAs].join("\n")}
      columns={[
        {
          header: "Name",
          sortValue: ({ name }) => name,
          cell: ({ name }) => (
            <Link to={page} params={{ ...params, name }}>
              {name}
            </Link>
          ),
        },
        { header: "Tool", sortValue: ({ tool }) => tool, cell: ({ tool }) => tool },
        {
          header: source,
          sortValue: ({ connection }) => connection,
          cell: ({ connection, ref }) => (
            <>
              {connection}
              {ref && <span className="text-muted"> @ {ref}</span>}
            </>
          ),
        },
        { header: "Into", sortValue: into, cell: into },
        { header: "Runs as", sortValue: ({ runAs }) => runAs, cell: ({ runAs }) => runAs },
      ]}
      empty={
        <EmptyState title={`No ${kind}s`} action={create}>
          {kind === "ingestion"
            ? "An ingestion copies tables from a connection into a namespace, as a service account."
            : "A transformation runs dbt models from a Git repository, building tables in a namespace."}
        </EmptyState>
      }
    />
  );
}
