import { useQueries, useSuspenseQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useRef, useState, useSyncExternalStore } from "react";
import { contents, useCatalogItems } from "#/components/catalogItems.ts";
import { Icon } from "#/components/Icon";
import { FilterInput } from "#/components/ui/FilterInput";
import { MenuItem } from "#/components/ui/Menu";
import { Tree, type TreeButton, type TreeItem } from "#/components/ui/Tree";
import { catalogsQuery, tableQuery } from "#/lib/api.ts";
import { type CatalogName, shortName } from "#/lib/insertName.ts";
import type { NameTarget } from "#/lib/nameTarget.ts";
import { useProject } from "#/lib/project.ts";
import { quotePath, selectAll } from "#/lib/sql.ts";
import { toast } from "#/lib/toast";

type TablePath = [catalog: string, namespace: string, table: string];

// An item's id is its path. Only the name of a column may hold a dot.
function pathOf(id: string) {
  const [catalog = "", namespace = "", table = "", ...column] = id.split(".");
  return { path: [catalog, namespace, table] as TablePath, column: column.join(".") };
}

function nameOf(id: string): CatalogName | null {
  const { path, column } = pathOf(id);
  if (column !== "") return { kind: "column", name: column };
  return path[2] === "" ? null : { kind: "table", path };
}

// On a phone the panel is most of the page, and the focus in the editor would bring up the keyboard.
const isNarrow = () => matchMedia("(max-width: 767px)").matches;
const INSERT_KEYS = /Mac|iPhone|iPad/.test(navigator.userAgent) ? "⌘Enter" : "Ctrl+Enter";

/** The catalogs that the SQL can name, beside its editor: a table or a column goes into the SQL from here. */
export function SqlCatalog({ target, onQuery }: { target: NameTarget; onQuery: (sql: string) => void }) {
  const project = useProject();
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  const [filter, setFilter] = useState("");
  const [expanded, setExpanded] = useState(new Set(catalogs.length === 1 ? catalogs.map(({ name }) => name) : []));
  const opened = [...expanded].filter((id) => nameOf(id)?.kind === "table");
  const tables = useQueries({
    queries: opened.map((id) => {
      const { queryKey, queryFn } = tableQuery(project.name, ...pathOf(id).path);
      return {
        queryKey,
        queryFn,
        select: (table: Awaited<ReturnType<NonNullable<typeof queryFn>>>) => table?.columns ?? null,
      };
    }),
  });
  // The menu, which holds the focus, closes only after its item was chosen.
  const focusEditor = useRef(false);

  const insertButton = (name: CatalogName): TreeButton => ({
    icon: "insert",
    label: `Insert ${shortName(name)} (${INSERT_KEYS})`,
    onClick: () => target.insert(name, { focus: !isNarrow() }),
  });

  const items = useCatalogItems(project.name, catalogs, expanded, (path) => {
    const id = path.join(".");
    const [catalog, namespace, table] = path;
    const name: CatalogName = { kind: "table", path };
    const read = opened.indexOf(id);
    return {
      id,
      label: table,
      icon: "table",
      branch: true,
      emptyLabel: "No columns",
      button: insertButton(name),
      actions: (
        <>
          <MenuItem
            onClick={() => {
              target.insert(name, { focus: false });
              focusEditor.current = !isNarrow();
            }}
          >
            <Icon name="insert" />
            Insert name
          </MenuItem>
          <MenuItem onClick={() => onQuery(selectAll(path))}>
            <Icon name="query" />
            Query
          </MenuItem>
          <MenuItem onClick={() => void copyName(quotePath(path))}>
            <Icon name="copy" />
            Copy name
          </MenuItem>
          <MenuItem
            render={
              <Link
                to="/p/$project/catalogs/$catalog/$namespace/$table"
                params={{ project: project.name, catalog, namespace, table }}
              />
            }
          >
            <Icon name="catalog" />
            Open in Catalogs
          </MenuItem>
        </>
      ),
      ...(read >= 0 &&
        contents(
          tables[read],
          ({ name, type }): TreeItem => ({
            id: `${id}.${name}`,
            label: name,
            trailing: type,
            button: insertButton({ kind: "column", name }),
          }),
        )),
    };
  });

  return (
    <div className="flex flex-col gap-2">
      {catalogs.length > 0 && <FilterInput label="Filter tables and columns" value={filter} onChange={setFilter} />}
      <Tree
        label="Catalog"
        items={items}
        expanded={expanded}
        onExpandedChange={setExpanded}
        menuFinalFocus={() => {
          const editor = focusEditor.current ? target.element() : null;
          focusEditor.current = false;
          return editor;
        }}
        onItemKeyDown={(event, item) => {
          if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey)) return;
          event.preventDefault();
          const name = nameOf(item.id);
          // The focus stays, for the next column.
          if (name) target.insert(name, { focus: false });
        }}
        filter={filter}
        empty={
          <p className="m-0 px-2 text-muted text-sm">
            {project.role === "owner" ? "No catalogs yet." : "No catalogs you may read."}
          </p>
        }
      />
    </div>
  );
}

async function copyName(name: string) {
  try {
    await navigator.clipboard.writeText(name);
    toast.add({ title: "Name copied to clipboard." });
  } catch {
    toast.add({ type: "error", title: "Could not copy the name.", description: `Copy it from here: ${name}` });
  }
}

/** Where a name from the panel goes, or where one just went. */
export function NameTargetLine({ target }: { target: NameTarget }) {
  const { line, message } = useSyncExternalStore(target.subscribe, target.getSnapshot);
  const text = message?.text ?? `Inserts into the query, ${line === null ? "at the end" : `line ${line}`}`;
  return (
    <div className="shrink-0 border-border border-t py-2 pr-3 pl-4 text-muted text-sm">
      <p className="m-0 flex items-center gap-2">
        <Icon name={message ? "check" : "insert"} className="shrink-0 text-accent" />
        <span title={text} className="min-w-0 truncate">
          {text}
        </span>
      </p>
      {/* Says what happened, and not each move of the cursor. */}
      <p role="status" className="sr-only">
        {message && <span key={message.id}>{message.text}</span>}
      </p>
    </div>
  );
}
