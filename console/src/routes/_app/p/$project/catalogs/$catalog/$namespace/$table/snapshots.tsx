import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { EmptyState } from "#/components/ui/EmptyState";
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
import { count, when } from "#/lib/format.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace/$table/snapshots")({
  component: Snapshots,
});

function Snapshots() {
  const { project, catalog, namespace, table: name } = Route.useParams();
  const { data: table } = useSuspenseQuery(tableQuery(project, catalog, namespace, name));
  if (!table) return null;
  if (table.snapshots.length === 0) {
    return <EmptyState title="No snapshots">Every write to the table makes one.</EmptyState>;
  }
  return (
    <Table>
      <TableHead>
        <TableRow>
          <TableColumnHeader>When</TableColumnHeader>
          <TableColumnHeader>Operation</TableColumnHeader>
          <TableColumnHeader>Rows added</TableColumnHeader>
          <TableColumnHeader>Rows in all</TableColumnHeader>
        </TableRow>
      </TableHead>
      <TableBody>
        {table.snapshots.map(({ writtenAt, operation, addedRows, rows }, index) => (
          <TableRow key={index}>
            <TableRowHeader>
              <time dateTime={writtenAt}>{when(writtenAt)}</time>
            </TableRowHeader>
            <TableCell>{operation}</TableCell>
            <TableCell>{count(addedRows)}</TableCell>
            <TableCell>{count(rows)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
