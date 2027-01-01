import type { Grant, Ingestion, Tool, Transformation } from "#/api";
import { holds } from "#/lib/objects.ts";

export type TargetKind = Tool["kind"];

/** An ingestion or a transformation. Only the latter has a ref and a path. */
export type Target = Ingestion & Partial<Pick<Transformation, "ref" | "path">>;

export const TARGETS = {
  ingestion: {
    one: "Ingestion",
    many: "Ingestions",
    source: "From",
    verb: "loads data into",
    list: "/p/$project/ingestions",
    page: "/p/$project/ingestions/$name",
    edit: "/p/$project/ingestions/$name/edit",
    tools: "/p/$project/ingestions/new-ingestion",
    form: "/p/$project/ingestions/new-ingestion/$tool",
  },
  transformation: {
    one: "Transformation",
    many: "Transformations",
    source: "Code",
    verb: "builds tables in",
    list: "/p/$project/transformations",
    page: "/p/$project/transformations/$name",
    edit: "/p/$project/transformations/$name/edit",
    tools: "/p/$project/transformations/new-transformation",
    form: "/p/$project/transformations/new-transformation/$tool",
  },
} as const;

export interface Use {
  kind: TargetKind;
  name: string;
}

export function usesOf(connection: string, targets: Record<TargetKind, Pick<Target, "name" | "connection">[]>): Use[] {
  return (["ingestion", "transformation"] as const).flatMap((kind) =>
    targets[kind].filter((target) => target.connection === connection).map(({ name }) => ({ kind, name })),
  );
}

/** Where a new one writes to, when the page before its form says so. */
export interface Destination {
  catalog?: string;
  namespace?: string;
}

export function destinationOf(search: Record<string, unknown>): Destination {
  return { catalog: text(search.catalog), namespace: text(search.namespace) };
}

function text(value: unknown) {
  return typeof value === "string" ? value : undefined;
}

export function canWrite(grants: Grant[], account: string, object: string) {
  return grants.some(
    ({ principal, level, object: on }) => principal.id === account && level === "write" && holds(on, object),
  );
}
