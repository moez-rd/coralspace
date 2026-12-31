import { type UseQueryResult, useQueries } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import type { Catalog, Project } from "#/api";
import { Icon } from "#/components/Icon";
import { Button } from "#/components/ui/Button";
import { FilterInput } from "#/components/ui/FilterInput";
import { Tooltip } from "#/components/ui/Tooltip";
import { Tree, type TreeItem } from "#/components/ui/Tree";
import { namespacesQuery, tablesQuery } from "#/lib/api.ts";
import { buttonStyles } from "#/lib/styles";

const PANEL_BUTTON = "border-transparent text-muted hover:text-text";

/** The project's catalogs as a tree, beside every page of Catalogs. It can be hidden. */
export function CatalogPanel({ project, catalogs }: { project: Project; catalogs: Catalog[] }) {
  const [hidden, setHidden] = useState(false);
  if (hidden) {
    return (
      <div className="sticky top-0 h-dvh shrink-0 border-border border-r bg-bg px-1.5 pt-4">
        <Tooltip label="Show catalogs panel" side="right">
          <Button
            type="button"
            variant="quiet"
            iconOnly
            aria-label="Show catalogs panel"
            className={PANEL_BUTTON}
            onClick={() => setHidden(false)}
          >
            <Icon name="panel-open" strokeWidth={2} />
          </Button>
        </Tooltip>
      </div>
    );
  }
  return (
    <aside
      aria-label="Catalog tree"
      className="sticky top-0 flex h-dvh w-[280px] shrink-0 flex-col border-border border-r bg-bg"
    >
      <div className="flex items-center justify-between gap-2 pt-4 pr-3 pb-2 pl-4">
        <h2 className="m-0 truncate">Catalogs</h2>
        <div className="flex items-center gap-0.5">
          {project.role === "owner" && (
            <Tooltip label="Create catalog">
              <Link
                to="/p/$project/catalogs/new-catalog"
                params={{ project: project.name }}
                aria-label="Create catalog"
                className={buttonStyles("quiet", `size-7 ${PANEL_BUTTON}`, { size: "sm", iconOnly: true })}
              >
                <Icon name="plus" />
              </Link>
            </Tooltip>
          )}
          <Tooltip label="Hide catalogs panel">
            <Button
              type="button"
              variant="quiet"
              size="sm"
              iconOnly
              aria-label="Hide catalogs panel"
              className={`size-7 ${PANEL_BUTTON}`}
              onClick={() => setHidden(true)}
            >
              <Icon name="panel-close" strokeWidth={2} />
            </Button>
          </Tooltip>
        </div>
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-2 pb-4">
        <CatalogTree project={project} catalogs={catalogs} />
      </div>
    </aside>
  );
}

function CatalogTree({ project, catalogs }: { project: Project; catalogs: Catalog[] }) {
  const navigate = useNavigate();
  const { catalog, namespace, table } = useParams({ strict: false });
  const path = [catalog, namespace, table].filter((name) => name !== undefined);
  const selected = path.length > 0 ? path.join(".") : undefined;
  const [filter, setFilter] = useState("");
  const [revealed, setRevealed] = useState<string>();
  const [expanded, setExpanded] = useState(new Set(catalogs.length === 1 ? catalogs.map(({ name }) => name) : []));
  // Every new selection opens the catalog and the namespace that hold it.
  if (selected && revealed !== selected) {
    setRevealed(selected);
    setExpanded(new Set([...expanded, path.slice(0, 1).join("."), path.slice(0, 2).join(".")]));
  }
  // What a catalog or a namespace holds is read when it first opens.
  const namespaces = useQueries({
    queries: catalogs.map(({ name }) => ({ ...namespacesQuery(project.name, name), enabled: expanded.has(name) })),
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
      ...tablesQuery(project.name, catalog, namespace),
      enabled: expanded.has(id),
    })),
  });
  const items = catalogs.map(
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
          ...contents(read, ({ name }) => ({ id: `${id}.${name}`, label: name, icon: "table" })),
        };
      }),
    }),
  );
  return (
    <>
      {catalogs.length > 0 && <FilterInput label="Filter catalogs" value={filter} onChange={setFilter} />}
      <Tree
        label="Catalogs"
        items={items}
        expanded={expanded}
        onExpandedChange={setExpanded}
        selected={selected}
        filter={filter}
        onActivate={({ id }) => {
          const [catalog = "", namespace, table] = id.split(".");
          const params = { project: project.name, catalog };
          if (namespace && table) {
            void navigate({
              to: "/p/$project/catalogs/$catalog/$namespace/$table",
              params: { ...params, namespace, table },
            });
          } else if (namespace) {
            void navigate({ to: "/p/$project/catalogs/$catalog/$namespace", params: { ...params, namespace } });
          } else {
            void navigate({ to: "/p/$project/catalogs/$catalog", params });
          }
        }}
        empty={<p className="m-0 px-2 text-muted text-sm">No catalogs</p>}
      />
    </>
  );
}

/** What a branch holds, once read. */
function contents<T>(read: UseQueryResult<T[] | null> | undefined, item: (one: T) => TreeItem): Partial<TreeItem> {
  if (read?.data !== undefined) return { children: (read.data ?? []).map(item) };
  if (read?.error) return { status: { error: read.error, retry: () => void read.refetch() } };
  return { status: "loading" };
}
