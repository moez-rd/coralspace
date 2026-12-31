import { Link, type LinkProps } from "@tanstack/react-router";
import type { FormEvent, ReactNode } from "react";
import { ErrorMessage } from "#/components/ErrorMessage";
import { PageHeader } from "#/components/PageHeader";
import type { BreadcrumbItem } from "#/components/ui/Breadcrumb";
import { Button } from "#/components/ui/Button";
import { buttonStyles } from "#/lib/styles";

/** A page that is one form: its sections, the error of the last try, then Cancel and the submit button. */
export function FormPage({
  breadcrumb,
  title,
  summary,
  submit,
  pending,
  isPending,
  error,
  cancel,
  note,
  actions,
  onSubmit,
  children,
}: {
  breadcrumb: BreadcrumbItem[];
  title: string;
  summary?: ReactNode;
  submit: string;
  /** The button's label while it runs: "Creating…". */
  pending: string;
  isPending: boolean;
  error: Error | null;
  /** Where Cancel leads. */
  cancel: { to: LinkProps["to"]; params: Record<string, string> };
  /** Beside the buttons: what submitting does. */
  note?: string;
  /** Buttons between Cancel and the submit button. */
  actions?: ReactNode;
  onSubmit: () => void;
  children: ReactNode;
}) {
  function handle(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    onSubmit();
  }
  return (
    <form onSubmit={handle} className="mx-auto flex w-full max-w-[784px] flex-col gap-6 px-8 pt-6 pb-12">
      <PageHeader breadcrumb={breadcrumb} title={title} summary={summary} />
      {children}
      <ErrorMessage error={error} />
      <div className="flex flex-wrap items-center justify-end gap-3">
        {note && <span className="mr-auto text-muted max-sm:w-full">{note}</span>}
        <Link to={cancel.to} params={cancel.params as never} className={buttonStyles("quiet")}>
          Cancel
        </Link>
        {actions}
        <Button type="submit" disabled={isPending}>
          {isPending ? pending : submit}
        </Button>
      </div>
    </form>
  );
}

export function FormSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex min-w-0 flex-col gap-4 rounded-lg border border-border bg-surface p-5">
      <h2 className="m-0">{title}</h2>
      {children}
    </section>
  );
}
