import { useSuspenseQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Icon } from "#/components/Icon";
import { Button } from "#/components/ui/Button";
import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from "#/components/ui/Menu";
import { targetsQuery } from "#/lib/api.ts";
import { ago } from "#/lib/format.ts";
import { useProject } from "#/lib/project.ts";
import { shownState } from "#/lib/runs.ts";
import { useRunNow } from "#/lib/startRun.ts";
import { TARGETS, type TargetKind } from "#/lib/targets.ts";

/** What writes to a namespace, and for owners the way to add to it. */
export function WriteMenu({ kind, catalog, namespace }: { kind: TargetKind; catalog: string; namespace: string }) {
  const project = useProject();
  const { data: targets } = useSuspenseQuery(targetsQuery(project.name, kind));
  const writers = targets.filter((target) => target.catalog === catalog && target.namespace === namespace);
  const run = useRunNow();
  const { tools } = TARGETS[kind];
  const into = `${catalog}.${namespace}`;
  const params = { project: project.name };
  return (
    <Menu>
      <MenuTrigger render={<Button type="button" variant={kind === "ingestion" ? "primary" : "quiet"} />}>
        <Icon name={`${kind}s`} />
        {kind === "ingestion" ? "Load data into" : "Transform into"} {into}
        <Icon name="chevron-down" />
      </MenuTrigger>
      <MenuContent align="end" className="min-w-72">
        {writers.length === 0 && <p className="m-0 px-3 py-1.5 text-muted text-sm">No {kind} writes here yet.</p>}
        {writers.map(({ name, tool, runAs, lastRun }) => (
          <MenuItem key={name} disabled={run.isPending} onClick={() => run.start({ kind, name })}>
            <Icon name="play" />
            <span className="flex flex-col">
              <span>Run {name} now</span>
              <span className="text-muted text-xs">
                {tool} · as {runAs}
                {lastRun && ` · last ${shownState(lastRun)} ${ago(lastRun.createdAt)}`}
              </span>
            </span>
          </MenuItem>
        ))}
        {project.role === "owner" && (
          <>
            <MenuSeparator />
            <MenuItem render={<Link to={tools} params={params} search={{ catalog, namespace }} />}>
              <Icon name="plus" />
              New {kind} into {into}
            </MenuItem>
          </>
        )}
      </MenuContent>
    </Menu>
  );
}
