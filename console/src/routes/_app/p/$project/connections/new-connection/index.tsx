import { createFileRoute } from "@tanstack/react-router";
import { ChoicePage } from "#/components/ChoicePage";
import { Banner } from "#/components/ui/Banner";
import { CONNECTION_KINDS } from "#/lib/connections.ts";
import { useProject } from "#/lib/project.ts";

// No connection can have this address: a name takes no hyphen.
export const Route = createFileRoute("/_app/p/$project/connections/new-connection/")({
  component: ConnectionKinds,
});

function ConnectionKinds() {
  const project = useProject();
  const params = { project: project.name };
  if (project.role !== "owner") {
    return (
      <div className="px-8 pt-10">
        <Banner tone="info">Only owners add connections.</Banner>
      </div>
    );
  }
  return (
    <ChoicePage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params },
        { label: "Connections", to: "/p/$project/connections", params },
        { label: "Add connection" },
      ]}
      title="Add connection"
      summary="Pick what to connect to."
      label="Kinds"
      choices={CONNECTION_KINDS.map(({ kind, title, hint }) => ({
        title,
        hint,
        to: "/p/$project/connections/new-connection/$kind",
        params: { ...params, kind },
      }))}
    />
  );
}
