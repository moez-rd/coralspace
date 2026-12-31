import { createFileRoute, Link } from "@tanstack/react-router";
import { ConnectionForm } from "#/components/ConnectionForm";
import { Banner } from "#/components/ui/Banner";
import { EmptyState } from "#/components/ui/EmptyState";
import { CONNECTION_KINDS } from "#/lib/connections.ts";
import { useProject } from "#/lib/project.ts";
import { buttonStyles } from "#/lib/styles";

export const Route = createFileRoute("/_app/p/$project/connections/new-connection/$kind")({
  component: NewConnection,
});

function NewConnection() {
  const project = useProject();
  const { kind } = Route.useParams();
  const picked = CONNECTION_KINDS.find((one) => one.kind === kind);
  const params = { project: project.name };
  if (project.role !== "owner") {
    return (
      <div className="px-8 pt-10">
        <Banner tone="info">Only owners add connections.</Banner>
      </div>
    );
  }
  if (!picked) {
    return (
      <div className="px-8 pt-10">
        <EmptyState
          title="No such kind of connection"
          action={
            <Link to="/p/$project/connections/new-connection" params={params} className={buttonStyles("quiet")}>
              See the kinds
            </Link>
          }
        />
      </div>
    );
  }
  return (
    <ConnectionForm
      key={kind}
      kind={picked.kind}
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params },
        { label: "Connections", to: "/p/$project/connections", params },
        { label: "Add connection", to: "/p/$project/connections/new-connection", params },
        { label: picked.title },
      ]}
      title="Add connection"
      summary={
        <>
          {picked.title} ·{" "}
          <Link to="/p/$project/connections/new-connection" params={params}>
            Change kind
          </Link>
        </>
      }
    />
  );
}
