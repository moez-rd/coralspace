import { useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link, Outlet, useMatch, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { dropTable } from "#/api";
import { DeleteDialog } from "#/components/DeleteDialog";
import { Icon } from "#/components/Icon";
import { ObjectNotFound } from "#/components/ObjectNotFound";
import { PageHeader } from "#/components/PageHeader";
import { Button } from "#/components/ui/Button";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "#/components/ui/Menu";
import { Tabs } from "#/components/ui/Tabs";
import { tableQuery, tablesQuery } from "#/lib/api.ts";
import { cn } from "#/lib/cn";
import { ago, bytes, plural } from "#/lib/format.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { selectAll } from "#/lib/sql.ts";
import { buttonStyles } from "#/lib/styles";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace/$table")({
  loader: ({ context, params: { project, catalog, namespace, table } }) =>
    context.queryClient.fetchQuery(tableQuery(project, catalog, namespace, table)),
  component: TableRoute,
});

function TableRoute() {
  const { catalog, namespace, table } = Route.useParams();
  // The key closes the dialog when the tree leads to another table.
  return <TablePage key={`${catalog}.${namespace}.${table}`} catalog={catalog} namespace={namespace} name={table} />;
}

function TablePage({ catalog, namespace, name }: { catalog: string; namespace: string; name: string }) {
  const project = useProject();
  const queryClient = useQueryClient();
  const { data: table } = useSuspenseQuery(tableQuery(project.name, catalog, namespace, name));
  const navigate = useNavigate();
  const [dropping, setDropping] = useState(false);
  const previewed = useMatch({
    from: "/_app/p/$project/catalogs/$catalog/$namespace/$table/preview",
    shouldThrow: false,
  });
  const inProject = { project: project.name };
  const inNamespace = { ...inProject, catalog, namespace };
  const path = `${catalog}.${namespace}.${name}`;
  const drop = useProjectChange(
    () => dropTable({ path: { ...inNamespace, table: name } }),
    async () => {
      toast.add({ title: `Dropped ${path}.` });
      // The grants went with the table, and one of them may have been all that showed the namespace to the user.
      const tables = await queryClient.fetchQuery(tablesQuery(project.name, catalog, namespace));
      void (tables
        ? navigate({ to: "/p/$project/catalogs/$catalog/$namespace", params: inNamespace })
        : navigate({ to: "/p/$project/catalogs", params: inProject }));
    },
  );
  if (!table) {
    // Just dropped here: the next page opens in a moment.
    if (drop.isPending || drop.isSuccess) return null;
    return <ObjectNotFound kind="Table" />;
  }
  const { current, snapshots } = table;
  // Only what the last writer said.
  const holds = [
    ...(current && current.rows !== null ? [plural(current.rows, "row")] : []),
    ...(current && current.bytes !== null ? [bytes(current.bytes)] : []),
  ];
  const params = { ...inNamespace, table: name };
  return (
    // The preview scrolls by itself, so that the names of its columns stay in view.
    <div className={cn("flex flex-col gap-5 px-8 pt-6", previewed ? "h-dvh" : "pb-12")}>
      <div className="-mx-8 flex flex-col gap-3 border-border border-b px-8">
        <PageHeader
          breadcrumb={[
            { label: project.displayName, to: "/p/$project", params: inProject },
            { label: "Catalogs", to: "/p/$project/catalogs", params: inProject },
            { label: catalog, to: "/p/$project/catalogs/$catalog", params: { ...inProject, catalog } },
            { label: namespace, to: "/p/$project/catalogs/$catalog/$namespace", params: inNamespace },
            { label: name },
          ]}
          title={path}
          summary={[...holds, current ? `last written ${ago(current.writtenAt)}` : "Not written yet"].join(" · ")}
          actions={
            <>
              <Link
                to="/p/$project/sql"
                params={inProject}
                search={{ q: selectAll([catalog, namespace, name]) }}
                className={buttonStyles("quiet")}
              >
                <Icon name="query" />
                Query
              </Link>
              {table.level === "write" && (
                <Menu>
                  <MenuTrigger render={<Button type="button" variant="quiet" iconOnly aria-label="More actions" />}>
                    <Icon name="more" />
                  </MenuTrigger>
                  <MenuContent align="end">
                    <MenuItem className="text-danger data-[highlighted]:text-danger" onClick={() => setDropping(true)}>
                      <Icon name="delete" />
                      Drop table
                    </MenuItem>
                  </MenuContent>
                </Menu>
              )}
            </>
          }
        />
        <Tabs
          label="Table"
          tabs={[
            { label: "Schema", to: "/p/$project/catalogs/$catalog/$namespace/$table", params },
            {
              label: "Snapshots",
              to: "/p/$project/catalogs/$catalog/$namespace/$table/snapshots",
              params,
              count: snapshots.length,
            },
            { label: "Preview", to: "/p/$project/catalogs/$catalog/$namespace/$table/preview", params },
            { label: "Access", to: "/p/$project/catalogs/$catalog/$namespace/$table/access", params },
          ]}
        />
      </div>
      <Outlet />
      {dropping && (
        <DeleteDialog
          name={name}
          title={`Drop ${path}?`}
          submit="Drop table"
          pending="Dropping…"
          isPending={drop.isPending}
          error={drop.error}
          onDelete={drop.mutate}
          onClose={() => setDropping(false)}
        >
          Its files are deleted
          {snapshots.length > 0 && `: ${[...holds, plural(snapshots.length, "snapshot")].join(", ")}`}. There is no
          undrop. Grants on the table go with it.
        </DeleteDialog>
      )}
    </div>
  );
}
