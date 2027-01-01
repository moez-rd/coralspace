import { Link, type LinkProps } from "@tanstack/react-router";
import { Icon } from "#/components/Icon";
import { PageHeader } from "#/components/PageHeader";
import type { BreadcrumbItem } from "#/components/ui/Breadcrumb";

export function ChoicePage({
  breadcrumb,
  title,
  summary,
  label,
  choices,
}: {
  breadcrumb: BreadcrumbItem[];
  title: string;
  summary: string;
  /** Names the list: "Kinds". */
  label: string;
  choices: {
    title: string;
    /** Muted, after the title. */
    detail?: string;
    hint: string;
    to: LinkProps["to"];
    params: Record<string, string>;
    search?: Record<string, string | undefined>;
  }[];
}) {
  return (
    <div className="mx-auto flex w-full max-w-[784px] flex-col gap-6 px-8 pt-6 pb-12">
      <PageHeader breadcrumb={breadcrumb} title={title} summary={summary} />
      <ul aria-label={label} className="m-0 grid list-none gap-3 p-0 sm:grid-cols-2">
        {choices.map((choice) => (
          <li key={choice.title} className="min-w-0">
            <Link
              to={choice.to}
              params={choice.params as never}
              search={choice.search as never}
              className="flex h-full items-start justify-between gap-3 rounded-lg border border-border bg-surface p-5 text-text hover:border-accent hover:no-underline focus-visible:outline-2 focus-visible:outline-accent focus-visible:outline-offset-2"
            >
              <span className="flex min-w-0 flex-col gap-1">
                <span className="font-semibold">
                  {choice.title}
                  {choice.detail && <span className="ml-2 font-normal text-muted text-sm">{choice.detail}</span>}
                </span>
                <span className="text-muted text-sm">{choice.hint}</span>
              </span>
              <Icon name="chevron-right" className="mt-0.5 text-muted" />
            </Link>
          </li>
        ))}
      </ul>
    </div>
  );
}
