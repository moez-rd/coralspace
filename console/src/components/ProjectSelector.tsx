import { Link, useNavigate } from "@tanstack/react-router";
import type { Me } from "#/api";
import { Icon } from "#/components/Icon";
import { COMBOBOX_FOOTER_ITEM, Combobox } from "#/components/ui/Combobox";
import { cn } from "#/lib/cn";
import { useCurrentProject } from "#/lib/project.ts";

function Initial({ name, className }: { name: string; className: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "grid shrink-0 place-items-center rounded-md bg-border font-semibold text-accent text-xs uppercase",
        className,
      )}
    >
      {[...name][0]}
    </span>
  );
}

export function ProjectSelector({ me }: { me: Me }) {
  const navigate = useNavigate();
  const current = useCurrentProject();
  if (me.projects.length === 0) {
    return <p className="m-0 px-2 py-1.5 text-muted text-sm">In no project</p>;
  }
  const label = current?.displayName ?? "Select a project";
  return (
    <Combobox
      items={me.projects}
      value={current ?? null}
      onValueChange={(project) => void navigate({ to: "/p/$project", params: { project: project.name } })}
      // Both names, since the filter looks in this text.
      itemToLabel={(project) => `${project.displayName} ${project.name}`}
      itemKey={(project) => project.name}
      renderItem={(project) => (
        <span className="flex min-w-0 items-center gap-2">
          <Initial name={project.displayName} className="size-6" />
          <span className="flex min-w-0 flex-col">
            <span className="truncate">{project.displayName}</span>
            <span className="truncate text-muted text-xs">{project.name}</span>
          </span>
        </span>
      )}
      trigger={
        <>
          {current && <Initial name={current.displayName} className="size-8" />}
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="truncate font-semibold text-sm text-text">{label}</span>
            {current && <span className="truncate text-muted text-xs">{current.name}</span>}
          </span>
          <Icon name="chevrons-up-down" className="text-muted" />
        </>
      }
      triggerLabel={`Project: ${label}`}
      triggerClassName="flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-hover focus-visible:-outline-offset-2 data-[popup-open]:bg-hover"
      filterLabel="Filter projects"
      empty="No matching projects"
      footer={
        me.platformAdmin
          ? (close) => (
              <Link to="/platform/projects" className={COMBOBOX_FOOTER_ITEM} onClick={close}>
                <Icon name="projects" />
                Platform: all projects
              </Link>
            )
          : undefined
      }
    />
  );
}
