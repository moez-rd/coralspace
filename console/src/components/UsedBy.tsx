import { type QueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Icon } from "#/components/Icon";
import { targetsQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";
import { TARGETS, type Use, usesOf } from "#/lib/targets.ts";

/** For the loader of a page that shows what uses a connection. */
export function loadUses(queryClient: QueryClient, project: string) {
  return Promise.all([
    queryClient.fetchQuery(targetsQuery(project, "ingestion")),
    queryClient.fetchQuery(targetsQuery(project, "transformation")),
  ]);
}

/** Tells what uses a connection, by the connection's name. */
export function useUses() {
  const project = useProject();
  const { data: ingestion } = useSuspenseQuery(targetsQuery(project.name, "ingestion"));
  const { data: transformation } = useSuspenseQuery(targetsQuery(project.name, "transformation"));
  return (connection: string) => usesOf(connection, { ingestion, transformation });
}

export function UseLink({ use: { kind, name } }: { use: Use }) {
  const project = useProject();
  return (
    <span className="inline-flex items-center gap-1.5">
      <Icon name={`${kind}s`} aria-hidden={false} aria-label={TARGETS[kind].one} className="text-muted" />
      <Link to={TARGETS[kind].page} params={{ project: project.name, name }}>
        {name}
      </Link>
    </span>
  );
}
