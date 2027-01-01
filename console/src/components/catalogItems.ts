import { type UseQueryResult, useQueries } from "@tanstack/react-query";
import type { Catalog } from "#/api";
import type { TreeItem } from "#/components/ui/Tree";
import { namespacesQuery, tablesQuery } from "#/lib/api.ts";

/** The catalogs as a tree, each item's id its path. What a catalog or a namespace holds is read when it first opens. */
export function useCatalogItems(
  project: string,
  catalogs: Catalog[],
  expanded: ReadonlySet<string>,
  tableItem: (path: [catalog: string, namespace: string, table: string]) => TreeItem,
) {
  const namespaces = useQueries({
    queries: catalogs.map(({ name }) => ({ ...namespacesQuery(project, name), enabled: expanded.has(name) })),
  });
  const known = catalogs.flatMap(({ name: catalog }, index) =>
    (namespaces[index]?.data ?? []).map(({ name: namespace }) => ({
      id: `${catalog}.${namespace}`,
      catalog,
      namespace,
    })),
  );
  const tables = useQueries({
    queries: known.map(({ id, catalog, namespace }) => ({
      ...tablesQuery(project, catalog, namespace),
      enabled: expanded.has(id),
    })),
  });
  return catalogs.map(
    ({ name: catalog }, index): TreeItem => ({
      id: catalog,
      label: catalog,
      icon: "database",
      branch: true,
      emptyLabel: "No namespaces",
      ...contents(namespaces[index], ({ name: namespace }) => {
        const id = `${catalog}.${namespace}`;
        const read = tables[known.findIndex((one) => one.id === id)];
        return {
          id,
          label: namespace,
          icon: "folder",
          branch: true,
          emptyLabel: "No tables",
          ...contents(read, ({ name }) => tableItem([catalog, namespace, name])),
        };
      }),
    }),
  );
}

/** What a branch holds, once read. */
export function contents<T>(
  read: UseQueryResult<T[] | null> | undefined,
  item: (one: T) => TreeItem,
): Partial<TreeItem> {
  if (read?.data !== undefined) return { children: (read.data ?? []).map(item) };
  if (read?.error) return { status: { error: read.error, retry: () => void read.refetch() } };
  return { status: "loading" };
}
