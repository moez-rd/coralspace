import { useSuspenseQuery } from "@tanstack/react-query";
import { ChoicePage } from "#/components/ChoicePage";
import { OwnersOnly } from "#/components/TargetNotices";
import { EmptyState } from "#/components/ui/EmptyState";
import { toolsQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";
import { type Destination, TARGETS, type TargetKind } from "#/lib/targets.ts";

export function TargetTools({ kind, destination }: { kind: TargetKind; destination: Destination }) {
  const project = useProject();
  const { data: tools } = useSuspenseQuery(toolsQuery(project.name));
  const { many, list, form } = TARGETS[kind];
  const params = { project: project.name };
  if (project.role !== "owner") return <OwnersOnly kind={kind} />;
  const choices = tools.filter((tool) => tool.kind === kind);
  if (choices.length === 0) {
    return (
      <div className="px-8 pt-10">
        <EmptyState title={`No tools for ${kind}s`}>The platform’s operator has turned them off.</EmptyState>
      </div>
    );
  }
  return (
    <ChoicePage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params },
        { label: many, to: list, params },
        { label: `Create ${kind}` },
      ]}
      title={`Create ${kind}`}
      summary={kind === "ingestion" ? "Pick the tool that loads the data." : "Pick the tool that builds the tables."}
      label="Tools"
      choices={choices.map(({ name, version, description }) => ({
        title: name,
        detail: version,
        hint: description,
        to: form,
        params: { ...params, tool: name },
        search: { ...destination },
      }))}
    />
  );
}
