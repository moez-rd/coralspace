import { Link } from "@tanstack/react-router";
import { Icon } from "#/components/Icon";
import { useProject } from "#/lib/project.ts";
import { TARGETS, type Use } from "#/lib/targets.ts";

export function TargetLink({ kind, name }: Use) {
  return (
    <span className="whitespace-nowrap">
      <Icon name={`${kind}s`} className="mr-1.5 inline text-muted" />
      <Link to={TARGETS[kind].page} params={{ project: useProject().name, name }}>
        {name}
      </Link>
    </span>
  );
}
