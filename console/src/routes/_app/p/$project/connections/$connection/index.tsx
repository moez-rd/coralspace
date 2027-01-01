import { useMutation, useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { type Connection, checkConnection, deleteConnection } from "#/api";
import { ConnectionNotFound } from "#/components/ConnectionNotFound";
import { DeleteDialog } from "#/components/DeleteDialog";
import { Icon } from "#/components/Icon";
import { PageHeader } from "#/components/PageHeader";
import { loadUses, UseLink, useUses } from "#/components/UsedBy";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "#/components/ui/Menu";
import { Properties, Property } from "#/components/ui/Properties";
import { connectionQuery } from "#/lib/api.ts";
import { addressOf, CONNECTION_KINDS } from "#/lib/connections.ts";
import { when } from "#/lib/format.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { buttonStyles } from "#/lib/styles";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/p/$project/connections/$connection/")({
  loader: ({ context, params }) => loadUses(context.queryClient, params.project),
  component: ConnectionPage,
});

function ConnectionPage() {
  const project = useProject();
  const { connection: name } = Route.useParams();
  const { data: connection } = useSuspenseQuery(connectionQuery(project.name, name));
  const uses = useUses()(name);
  const navigate = useNavigate();
  const [deleting, setDeleting] = useState(false);
  const params = { project: project.name };
  const path = { ...params, connection: name };
  const check = useMutation({ mutationFn: () => checkConnection({ path }) });
  const remove = useProjectChange(
    () => deleteConnection({ path }),
    () => {
      toast.add({ title: `Deleted ${name}.` });
      void navigate({ to: "/p/$project/connections", params });
    },
  );
  if (!connection) {
    // Just deleted here: the list opens in a moment.
    if (remove.isPending || remove.isSuccess) return null;
    return <ConnectionNotFound />;
  }
  const kind = CONNECTION_KINDS.find((one) => one.kind === connection.kind)?.title;
  return (
    <div className="flex flex-col gap-5 px-8 pt-6 pb-12">
      <div className="-mx-8 border-border border-b px-8 pb-5">
        <PageHeader
          breadcrumb={[
            { label: project.displayName, to: "/p/$project", params },
            { label: "Connections", to: "/p/$project/connections", params },
            { label: name },
          ]}
          title={name}
          summary={`${kind} · ${addressOf(connection)}`}
          actions={
            <>
              <Button type="button" variant="quiet" disabled={check.isPending} onClick={() => check.mutate()}>
                <Icon name="refresh" />
                {check.isPending ? "Checking…" : "Check"}
              </Button>
              {project.role === "owner" && (
                <>
                  <Link to="/p/$project/connections/$connection/edit" params={path} className={buttonStyles("quiet")}>
                    <Icon name="rename" />
                    Edit
                  </Link>
                  <Menu>
                    <MenuTrigger render={<Button type="button" variant="quiet" iconOnly aria-label="More actions" />}>
                      <Icon name="more" />
                    </MenuTrigger>
                    <MenuContent align="end">
                      <MenuItem
                        className="text-danger data-[highlighted]:text-danger"
                        onClick={() => setDeleting(true)}
                      >
                        <Icon name="delete" />
                        Delete connection
                      </MenuItem>
                    </MenuContent>
                  </Menu>
                </>
              )}
            </>
          }
        />
      </div>
      {check.isSuccess && (
        <Banner tone="ok" role="status" className="mb-0" onDismiss={check.reset}>
          The check passed:{" "}
          {connection.kind === "git" ? "the server listed the branches and tags" : "the server let the user in"}.
        </Banner>
      )}
      {check.error && (
        <Banner tone="fail" role="alert" className="mb-0" title="The check failed" onDismiss={check.reset}>
          {check.error.message}
        </Banner>
      )}
      <Properties columns={2}>
        <ConnectionProperties connection={connection} />
        <Property label="Changed">
          <time dateTime={connection.changedAt}>{when(connection.changedAt)}</time>
        </Property>
      </Properties>
      <section className="flex flex-col gap-3">
        <h2 className="m-0">Used by</h2>
        {uses.length === 0 && <p className="m-0 text-muted">No ingestion or transformation.</p>}
        <ul className="m-0 flex list-none flex-col gap-1.5 p-0 empty:hidden">
          {uses.map((use) => (
            <li key={use.name}>
              <UseLink use={use} />
            </li>
          ))}
        </ul>
      </section>
      {deleting && (
        <DeleteDialog
          submit="Delete connection"
          name={name}
          title={`Delete ${name}?`}
          isPending={remove.isPending}
          error={remove.error}
          onDelete={remove.mutate}
          onClose={() => setDeleting(false)}
        >
          {connection.hasSecret && `Its saved ${connection.kind === "git" ? "token" : "password"} goes with it. `}
          The name can be used again.
        </DeleteDialog>
      )}
    </div>
  );
}

function ConnectionProperties({ connection: { postgres, git, hasSecret } }: { connection: Connection }) {
  const secret = hasSecret ? "Saved. It is never shown." : "None";
  return (
    <>
      {postgres && (
        <>
          <Property label="Host">{postgres.host}</Property>
          <Property label="Port">{postgres.port}</Property>
          <Property label="Database">{postgres.database}</Property>
          <Property label="User">{postgres.user}</Property>
          <Property label="TLS (sslmode)" note={postgres.ca && "With a CA of its own"}>
            {postgres.sslmode}
          </Property>
          <Property label="Password">{secret}</Property>
        </>
      )}
      {git && (
        <>
          <Property label="URL">{git.url}</Property>
          <Property label="Username">{git.username}</Property>
          <Property label="Token">{secret}</Property>
        </>
      )}
    </>
  );
}
