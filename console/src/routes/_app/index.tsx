import { createFileRoute, Link, Navigate } from "@tanstack/react-router";
import { Icon } from "#/components/Icon";
import { useMe } from "#/lib/project.ts";
import { buttonStyles } from "#/lib/styles";

export const Route = createFileRoute("/_app/")({
  component: Home,
});

function Home() {
  const me = useMe();
  const first = me.projects[0];
  if (first) return <Navigate to="/p/$project" params={{ project: first.name }} replace />;
  return (
    <div className="grid min-h-dvh place-items-center px-8">
      <div className="flex max-w-lg flex-col items-center gap-4 text-center">
        <span className="grid size-12 place-items-center rounded-full bg-neutral-bg text-neutral">
          <Icon name="projects" />
        </span>
        <h1 className="m-0">You are in no project yet</h1>
        <p className="m-0 text-muted">
          An owner of a project adds you by your email, <strong className="text-text">{me.email}</strong>. Ask one, or a
          platform admin, to add you. The project shows here once you are in it.
        </p>
        {me.platformAdmin && (
          <>
            <p className="m-0 text-muted">As a platform admin you create projects and name their owners.</p>
            <Link to="/platform/projects" className={buttonStyles("primary")}>
              <Icon name="projects" />
              Platform: projects
            </Link>
          </>
        )}
      </div>
    </div>
  );
}
