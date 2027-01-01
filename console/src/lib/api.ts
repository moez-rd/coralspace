import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import {
  type ErrorModel,
  getConnection,
  getIngestion,
  getMe,
  getPlatformMemory,
  getProjectMemory,
  getRun,
  getTable,
  getTransformation,
  listCatalogs,
  listConnectionRefs,
  listConnections,
  listGrants,
  listIngestionRuns,
  listIngestions,
  listMembers,
  listNamespaces,
  listPlatformProjects,
  listRuns,
  listServiceAccounts,
  listStorages,
  listTables,
  listTools,
  listTransformationRuns,
  listTransformations,
  type RunSummary,
  runSql,
} from "#/api";
import { client } from "#/api/client.gen.ts";
import { isActive } from "#/lib/runs.ts";
import { selectAll } from "#/lib/sql.ts";
import type { Target, TargetKind, Use } from "#/lib/targets.ts";

export class ApiError extends Error {
  readonly status: number;
  /**
   * The field of the request's body that was refused, such as `displayName`, or `host` for
   * `postgres.host`. A tool's parameter keeps its `parameters.`: it may be called as another field of the form.
   */
  readonly field: string | undefined;

  constructor(status: number, message: string, field?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.field = field;
  }
}

// The generated client throws the body of an error answer, which holds no status when a proxy in between wrote it.
client.interceptors.error.use((error, response) => {
  if (!response || response.ok) return error;
  return apiError(response, error);
});

export function apiError(response: Pick<Response, "status" | "statusText">, body: unknown) {
  const { detail, errors } = (body ?? {}) as Partial<ErrorModel>;
  if (typeof detail !== "string") {
    return new ApiError(response.status, `${response.status} ${response.statusText}`.trim());
  }
  const field = errors?.[0]?.location?.match(/^body\.(?:\w+\.)*?((?:parameters\.)?\w+)$/)?.[1];
  // The API writes reasons as Go does, without a capital letter and a full stop.
  // Those of DuckDB have their own end.
  const end = /[.!?]$|\n/.test(detail) ? "" : ".";
  return new ApiError(response.status, `${detail.charAt(0).toUpperCase()}${detail.slice(1)}${end}`, field);
}

/** What a form shows under its field `name`. */
export function fieldError(error: Error | null, name: string) {
  return error instanceof ApiError && error.field === name ? error.message : null;
}

/** What a form shows for all of it: an error that belongs to none of its `fields`. */
export function formError(error: Error | null, fields: string[]) {
  return fields.some((name) => fieldError(error, name)) ? null : error;
}

/** The answer's data, or null for what is not there. What the user may not read looks the same. */
async function orNull<T>(answer: Promise<{ data: T }>) {
  try {
    return (await answer).data;
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return null;
    throw error;
  }
}

export const meQuery = queryOptions({
  queryKey: ["me"],
  queryFn: async () => (await getMe()).data,
});

export const membersQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "members"],
    queryFn: async () => (await listMembers({ path: { project } })).data,
  });

/** For owners only. */
export const serviceAccountsQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "service-accounts"],
    queryFn: async () => (await listServiceAccounts({ path: { project } })).data,
  });

export const grantsQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "grants"],
    queryFn: async () => (await listGrants({ path: { project } })).data,
  });

export const catalogsQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "catalogs"],
    queryFn: async () => (await listCatalogs({ path: { project } })).data,
  });

export const connectionsQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "connections"],
    queryFn: async () => (await listConnections({ path: { project } })).data,
  });

export const connectionQuery = (project: string, connection: string) =>
  queryOptions({
    queryKey: ["projects", project, "connections", connection],
    queryFn: () => orNull(getConnection({ path: { project, connection } })),
  });

export const refsQuery = (project: string, connection: string) =>
  queryOptions({
    queryKey: ["projects", project, "connections", connection, "refs"],
    queryFn: async () => (await listConnectionRefs({ path: { project, connection } })).data,
  });

export const toolsQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "tools"],
    queryFn: async () => (await listTools({ path: { project } })).data,
  });

export const targetsQuery = (project: string, kind: TargetKind) =>
  queryOptions({
    queryKey: ["projects", project, `${kind}s`],
    queryFn: async (): Promise<Target[]> =>
      (await (kind === "ingestion" ? listIngestions : listTransformations)({ path: { project } })).data,
    refetchInterval: ({ state }) => whileActive(state.data?.flatMap(({ lastRun }) => lastRun ?? [])),
  });

export const targetQuery = (project: string, kind: TargetKind, name: string) =>
  queryOptions({
    queryKey: ["projects", project, `${kind}s`, name],
    queryFn: () =>
      orNull<Target>((kind === "ingestion" ? getIngestion : getTransformation)({ path: { project, name } })),
  });

/** A list of runs is read again until all of them have ended. */
function whileActive(runs: RunSummary[] = []) {
  return runs.some(isActive) && 5_000;
}

const RUNS_PAGE = 200;

/** A project's runs, or those `of` one ingestion or transformation, the newest first. */
export const runsQuery = (project: string, of?: Use) =>
  infiniteQueryOptions({
    queryKey: ["projects", project, "runs", "all", of],
    queryFn: async ({ pageParam: after }) => {
      const query = { after, limit: RUNS_PAGE };
      if (!of) return (await listRuns({ path: { project }, query })).data;
      const list = of.kind === "ingestion" ? listIngestionRuns : listTransformationRuns;
      // Without the target, its page says so.
      return (await orNull(list({ path: { project, name: of.name }, query }))) ?? [];
    },
    initialPageParam: 0,
    getNextPageParam: (page) => (page.length === RUNS_PAGE ? page.at(-1)?.number : undefined),
    refetchInterval: ({ state }) => whileActive(state.data?.pages.flat()),
  });

/** Read again with the project's runs, which change it. */
export const projectMemoryQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "runs", "memory"],
    queryFn: async () => (await getProjectMemory({ path: { project } })).data,
    refetchInterval: 5_000,
  });

export const recentRunsQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "runs", "recent"],
    queryFn: async () => (await listRuns({ path: { project }, query: { limit: 8 } })).data,
    refetchInterval: ({ state }) => whileActive(state.data),
  });

export const runQuery = (project: string, run: number) =>
  queryOptions({
    queryKey: ["projects", project, "runs", run],
    queryFn: () => orNull(getRun({ path: { project, run } })),
  });

/** For owners only. */
export const storagesQuery = (project: string) =>
  queryOptions({
    queryKey: ["projects", project, "storages"],
    queryFn: async () => (await listStorages({ path: { project } })).data,
  });

export const namespacesQuery = (project: string, catalog: string) =>
  queryOptions({
    queryKey: ["projects", project, "catalogs", catalog, "namespaces"],
    queryFn: () => orNull(listNamespaces({ path: { project, catalog } })),
  });

export const tablesQuery = (project: string, catalog: string, namespace: string) =>
  queryOptions({
    queryKey: ["projects", project, "catalogs", catalog, "namespaces", namespace, "tables"],
    queryFn: () => orNull(listTables({ path: { project, catalog, namespace } })),
  });

export const tableQuery = (project: string, catalog: string, namespace: string, table: string) =>
  queryOptions({
    queryKey: ["projects", project, "catalogs", catalog, "namespaces", namespace, "tables", table],
    queryFn: () => orNull(getTable({ path: { project, catalog, namespace, table } })),
  });

export const previewQuery = (project: string, catalog: string, namespace: string, table: string) =>
  queryOptions({
    queryKey: ["projects", project, "catalogs", catalog, "namespaces", namespace, "tables", table, "preview"],
    queryFn: async ({ signal }) =>
      (
        await runSql({
          path: { project },
          body: { sql: selectAll([catalog, namespace, table]), rowLimit: 100 },
          signal,
        })
      ).data,
    // It takes one of the user's places for a query: it is read when its tab opens, and not when the window is shown again.
    staleTime: Number.POSITIVE_INFINITY,
    gcTime: 0,
  });

export const platformMemoryQuery = queryOptions({
  queryKey: ["platform", "memory"],
  queryFn: async () => (await getPlatformMemory()).data,
});

export const platformProjectsQuery = queryOptions({
  queryKey: ["platform", "projects"],
  queryFn: async () => (await listPlatformProjects()).data,
});
