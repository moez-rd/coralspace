import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { Properties, Property } from "#/components/ui/Properties";
import {
  Table,
  TableBody,
  TableCell,
  TableColumnHeader,
  TableHead,
  TableRow,
  TableRowHeader,
} from "#/components/ui/Table";
import { tableQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace/$table/")({
  component: Schema,
});

function Schema() {
  const { project, catalog, namespace, table: name } = Route.useParams();
  const { data: table } = useSuspenseQuery(tableQuery(project, catalog, namespace, name));
  if (!table) return null;
  return (
    <div className="grid items-start gap-8 xl:grid-cols-[minmax(0,1fr)_16rem]">
      <Table>
        <TableHead>
          <TableRow>
            <TableColumnHeader className="w-12">#</TableColumnHeader>
            <TableColumnHeader>Column</TableColumnHeader>
            <TableColumnHeader>Type</TableColumnHeader>
            <TableColumnHeader>Required</TableColumnHeader>
          </TableRow>
        </TableHead>
        <TableBody>
          {table.columns.map((column, index) => (
            <TableRow key={column.name}>
              <TableCell className="text-muted">{index + 1}</TableCell>
              <TableRowHeader>{column.name}</TableRowHeader>
              <TableCell className="text-muted text-sm [overflow-wrap:anywhere]">{column.type}</TableCell>
              <TableCell>{column.required ? "yes" : <span className="text-muted">no</span>}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <section className="flex flex-col gap-3">
        <h2 className="m-0">About</h2>
        <Properties>
          <Property label="Table UUID">{table.uuid}</Property>
          <Property label="Created">
            <time dateTime={table.createdAt}>{when(table.createdAt)}</time>
          </Property>
        </Properties>
      </section>
    </div>
  );
}
