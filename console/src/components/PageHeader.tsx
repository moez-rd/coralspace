import type { ReactNode } from "react";
import { Breadcrumb, type BreadcrumbItem } from "#/components/ui/Breadcrumb";

export function PageHeader({
  breadcrumb,
  title,
  badge,
  summary,
  actions,
}: {
  breadcrumb: BreadcrumbItem[];
  title: string;
  badge?: ReactNode;
  summary?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <header className="flex flex-col gap-1">
      <Breadcrumb items={breadcrumb} />
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <h1 className="m-0 min-w-0">
            <span className="truncate">{title}</span>
          </h1>
          {badge}
        </div>
        {actions && <div className="flex items-center gap-2">{actions}</div>}
      </div>
      {summary && <p className="m-0 text-muted">{summary}</p>}
    </header>
  );
}
