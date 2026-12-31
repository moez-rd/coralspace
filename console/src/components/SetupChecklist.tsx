import { Link } from "@tanstack/react-router";
import type { Project } from "#/api";
import { Icon } from "#/components/Icon";
import { cn } from "#/lib/cn";
import type { ProjectPage } from "#/lib/project.ts";
import { buttonStyles } from "#/lib/styles";

export interface SetupStep {
  title: string;
  hint: string;
  done: boolean;
  /** The page of the project where the step is done. */
  to: ProjectPage;
}

/** What an owner does, in order, until the project has its first run. */
export function SetupChecklist({
  project,
  steps,
}: {
  project: Pick<Project, "name" | "displayName">;
  steps: SetupStep[];
}) {
  const next = steps.findIndex((step) => !step.done);
  return (
    <section className="flex flex-col gap-4 rounded-lg border border-border bg-surface p-5">
      <div className="flex items-baseline justify-between gap-3">
        <div>
          <h2 className="m-0">Set up {project.displayName}</h2>
          <p className="m-0 text-muted">The steps to a first run. This list goes once the project has a run.</p>
        </div>
        {steps.length > 0 && (
          <span className="shrink-0 text-muted text-sm">
            {steps.filter((step) => step.done).length} of {steps.length} done
          </span>
        )}
      </div>
      {steps.length > 0 && (
        <ol className="m-0 grid list-none gap-2 p-0 sm:grid-cols-2">
          {steps.map((step, index) => (
            <li key={step.title}>
              <Link
                to={step.to}
                params={{ project: project.name }}
                className={cn(
                  "flex h-full items-start gap-3 rounded-md border p-3 text-text hover:no-underline focus-visible:outline-2 focus-visible:outline-accent focus-visible:outline-offset-2",
                  index === next ? "border-accent bg-info-bg/40" : "border-border hover:border-border-field",
                )}
              >
                <span
                  className={cn(
                    "mt-0.5 grid size-6 shrink-0 place-items-center rounded-full font-semibold text-xs",
                    step.done ? "bg-ok-bg text-ok" : "bg-neutral-bg text-neutral",
                  )}
                >
                  {step.done ? <Icon name="check" aria-hidden={false} aria-label="Done" /> : index + 1}
                </span>
                <span className="flex min-w-0 flex-col">
                  <span className={cn("font-semibold", step.done && "text-muted line-through")}>{step.title}</span>
                  <span className="text-muted text-sm">{step.hint}</span>
                </span>
                {index === next && <span className={buttonStyles("primary", "ml-auto", { size: "sm" })}>Start</span>}
              </Link>
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}
