import { Link } from "@tanstack/react-router";
import type { Project } from "#/api";
import { AccountMenu } from "#/components/AccountMenu.tsx";
import { Icon, type IconName } from "#/components/Icon";
import { ProjectSelector } from "#/components/ProjectSelector.tsx";
import { type ProjectPage, useCurrentProject, useMe } from "#/lib/project.ts";

interface Page {
  label: string;
  icon: IconName;
  to: ProjectPage;
  /** Shown to owners only: members can do nothing there. */
  owners?: boolean;
}

const PAGES: { group?: string; pages: Page[] }[] = [
  {
    pages: [
      { label: "Overview", icon: "overview", to: "/p/$project" },
      { label: "Catalogs", icon: "catalog", to: "/p/$project/catalogs" },
      { label: "SQL", icon: "query", to: "/p/$project/sql" },
      { label: "Ingestions", icon: "ingestions", to: "/p/$project/ingestions" },
      { label: "Transformations", icon: "transformations", to: "/p/$project/transformations" },
      { label: "Runs", icon: "runs", to: "/p/$project/runs" },
    ],
  },
  {
    group: "Setup",
    pages: [
      { label: "Connections", icon: "connections", to: "/p/$project/connections" },
      { label: "Storage", icon: "database", to: "/p/$project/storage", owners: true },
      { label: "Access", icon: "access", to: "/p/$project/access" },
      { label: "Settings", icon: "settings", to: "/p/$project/settings" },
    ],
  },
];

export function Sidebar() {
  const me = useMe();
  const project = useCurrentProject();
  return (
    <aside className="sticky top-0 flex h-dvh w-60 shrink-0 flex-col border-border border-r bg-bg">
      <div className="flex py-3 pr-3 pl-4">
        <Link to="/" className="flex items-center gap-2 rounded-sm font-semibold text-text hover:no-underline">
          <img src="/icon.svg" alt="" className="size-7" />
          Coralspace
        </Link>
      </div>
      <div className="border-border border-y px-3 py-2">
        <ProjectSelector me={me} />
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-3 py-2">{project && <ProjectPages project={project} />}</div>
      <div className="border-border border-t px-3 py-2">
        <AccountMenu me={me} />
      </div>
    </aside>
  );
}

function ProjectPages({ project }: { project: Project }) {
  const groups = PAGES.map(({ group, pages }) => ({
    group,
    pages: pages.filter((page) => !page.owners || project.role === "owner"),
  })).filter(({ pages }) => pages.length > 0);
  return (
    <nav aria-label="Project" className="flex flex-col gap-4">
      {groups.map(({ group, pages }) => (
        <div key={group ?? ""}>
          {group && <p className="mb-1 px-2.5 font-semibold text-muted text-xs">{group}</p>}
          <ul className="m-0 flex list-none flex-col gap-0.5 p-0">
            {pages.map((page) => (
              <li key={page.label}>
                <Link
                  to={page.to}
                  params={{ project: project.name }}
                  activeOptions={{ exact: page.to === "/p/$project" }}
                  className="flex h-8 items-center gap-2.5 rounded-md px-2.5 text-text transition-colors hover:bg-hover hover:no-underline focus-visible:outline-2 focus-visible:outline-accent focus-visible:-outline-offset-2 data-[status=active]:bg-info-bg data-[status=active]:font-semibold data-[status=active]:text-info [&_svg]:text-muted data-[status=active]:[&_svg]:text-info"
                >
                  <Icon name={page.icon} strokeWidth={2} />
                  {page.label}
                </Link>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </nav>
  );
}
