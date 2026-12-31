import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import { ConnectionForm } from "#/components/ConnectionForm";
import { ConnectionNotFound } from "#/components/ConnectionNotFound";
import { Banner } from "#/components/ui/Banner";
import { connectionQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/connections/$connection/edit")({
  component: EditConnection,
});

function EditConnection() {
  const project = useProject();
  const { connection: name } = Route.useParams();
  const { data } = useSuspenseQuery(connectionQuery(project.name, name));
  // As it was when the form opened: once saved under a new name, nothing has the old one.
  const [saved] = useState(data);
  const params = { project: project.name };
  if (project.role !== "owner") {
    return (
      <div className="px-8 pt-10">
        <Banner tone="info">Only owners change connections.</Banner>
      </div>
    );
  }
  if (!saved) return <ConnectionNotFound />;
  return (
    <ConnectionForm
      kind={saved.kind}
      saved={saved}
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params },
        { label: "Connections", to: "/p/$project/connections", params },
        { label: saved.name, to: "/p/$project/connections/$connection", params: { ...params, connection: saved.name } },
        { label: "Edit" },
      ]}
      title={`Edit ${saved.name}`}
    />
  );
}
