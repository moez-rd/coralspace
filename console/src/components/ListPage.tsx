import { type ReactNode, useState } from "react";
import { PageHeader } from "#/components/PageHeader";
import type { BreadcrumbItem } from "#/components/ui/Breadcrumb";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { FilterInput } from "#/components/ui/FilterInput";
import {
  Table,
  TableBody,
  TableCell,
  TableColumnHeader,
  TableHead,
  TableRow,
  TableRowHeader,
} from "#/components/ui/Table";
import { type TabLink, Tabs } from "#/components/ui/Tabs";
import { nextSort, type Sort, type SortValue, sortRows } from "#/lib/sort";

export interface ListColumn<T> {
  header: string;
  cell: (row: T) => ReactNode;
  /** With it, the header sorts the list. */
  sortValue?: (row: T) => SortValue;
}

/** A page that is a table of one kind of object, with a filter. The first column names the row. */
export function ListPage<T>({
  breadcrumb,
  title,
  action,
  tabs,
  banner,
  noun,
  rows,
  columns,
  rowKey,
  rowActions,
  filterText,
  empty,
  below,
  children,
}: {
  breadcrumb: BreadcrumbItem[];
  title: string;
  action?: ReactNode;
  /** Of a page that is several lists, this one among them. */
  tabs?: TabLink[];
  banner?: ReactNode;
  /** One and many: ["project", "projects"]. */
  noun: [string, string];
  rows: T[];
  columns: ListColumn<T>[];
  rowKey: (row: T) => string;
  /** A row's menu, at its end. */
  rowActions?: (row: T) => ReactNode;
  /** The text the filter looks in. */
  filterText: (row: T) => string;
  /** Stands in for the table while there is no row at all. */
  empty: ReactNode;
  /** A note under the table. */
  below?: ReactNode;
  /** The page's dialogs. */
  children?: ReactNode;
}) {
  const [filter, setFilter] = useState("");
  const [sort, setSort] = useState<Sort<number>>();
  const [one, many] = noun;

  const wanted = filter.trim().toLowerCase();
  const matching = rows.filter((row) => filterText(row).toLowerCase().includes(wanted));
  const sortValue = sort && columns[sort.column]?.sortValue;
  const shown = sortValue ? sortRows(matching, sortValue, sort.direction) : matching;

  return (
    <div className="flex flex-col gap-5 px-8 pt-6 pb-12">
      {tabs ? (
        <div className="-mx-8 flex flex-col gap-3 border-border border-b px-8">
          <PageHeader breadcrumb={breadcrumb} title={title} actions={action} />
          <Tabs label={title} tabs={tabs} />
        </div>
      ) : (
        <PageHeader breadcrumb={breadcrumb} title={title} actions={action} />
      )}
      {banner}
      {rows.length === 0 ? (
        empty
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <FilterInput label={`Filter ${many}`} value={filter} onChange={setFilter} className="w-80 max-w-full" />
            <span role="status" className="text-muted text-sm">
              {shown.length < rows.length && `${shown.length} of `}
              {rows.length} {rows.length === 1 ? one : many}
            </span>
          </div>
          {shown.length === 0 ? (
            <EmptyState
              title="No matches"
              action={
                <Button type="button" variant="quiet" onClick={() => setFilter("")}>
                  Clear filter
                </Button>
              }
            >
              No {one} matches “{filter.trim()}”.
            </EmptyState>
          ) : (
            <Table className="min-w-[44rem]">
              <TableHead>
                <TableRow>
                  {columns.map((column, index) => (
                    <TableColumnHeader
                      key={column.header}
                      sort={sort?.column === index ? sort.direction : undefined}
                      onSort={column.sortValue && (() => setSort(nextSort(sort, index)))}
                    >
                      {column.header}
                    </TableColumnHeader>
                  ))}
                  {rowActions && (
                    <TableColumnHeader className="w-14">
                      <span className="sr-only">Actions</span>
                    </TableColumnHeader>
                  )}
                </TableRow>
              </TableHead>
              <TableBody>
                {shown.map((row) => (
                  <TableRow key={rowKey(row)}>
                    {columns.map((column, index) =>
                      index === 0 ? (
                        <TableRowHeader key={column.header}>{column.cell(row)}</TableRowHeader>
                      ) : (
                        <TableCell key={column.header}>{column.cell(row)}</TableCell>
                      ),
                    )}
                    {rowActions && <TableCell>{rowActions(row)}</TableCell>}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </>
      )}
      {below}
      {children}
    </div>
  );
}
