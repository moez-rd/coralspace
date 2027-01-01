import { useQuery, useSuspenseInfiniteQuery, useSuspenseQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { deleteIngestion, deleteTransformation, type Tool } from "#/api";
import { DeleteDialog } from "#/components/DeleteDialog";
import { Icon } from "#/components/Icon";
import { PageHeader } from "#/components/PageHeader";
import { ParameterProperties } from "#/components/ParameterProperties";
import { OlderRuns, RunTable, useRunColumns } from "#/components/RunTable";
import { NoWrite, TargetNotFound } from "#/components/TargetNotices";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "#/components/ui/Menu";
import { Properties, Property } from "#/components/ui/Properties";
import { namespacesQuery, runsQuery, targetQuery, toolsQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { shownParameters } from "#/lib/parameters.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { useRunNow } from "#/lib/startRun.ts";
import { buttonStyles } from "#/lib/styles";
import { TARGETS, type Target, type TargetKind } from "#/lib/targets.ts";
import { toast } from "#/lib/toast";

export function TargetDetail({ kind, name }: { kind: TargetKind; name: string }) {
  const project = useProject();
  const navigate = useNavigate();
  const { data: target } = useSuspenseQuery(targetQuery(project.name, kind, name));
  const { data: tools } = useSuspenseQuery(toolsQuery(project.name));
  const [deleting, setDeleting] = useState(false);
  const run = useRunNow();
  const { many, verb, list, edit } = TARGETS[kind];
  const params = { project: project.name };
  const path = { ...params, name };
  const remove = useProjectChange(
    () => (kind === "ingestion" ? deleteIngestion : deleteTransformation)({ path }),
    () => {
      toast.add({ title: `Deleted ${name}.` });
      void navigate({ to: list, params });
    },
  );
  if (!target) {
    // Just deleted here: the list opens in a moment.
    if (remove.isPending || remove.isSuccess) return null;
    return <TargetNotFound kind={kind} />;
  }
  const into = `${target.catalog}.${target.namespace}`;
  const tool = tools.find((one) => one.kind === kind && one.name === target.tool);
  return (
    <div className="flex flex-col gap-6 px-8 pt-6 pb-12">
      <div className="-mx-8 border-border border-b px-8 pb-5">
        <PageHeader
          breadcrumb={[
            { label: project.displayName, to: "/p/$project", params },
            { label: many, to: list, params },
            { label: name },
          ]}
          title={name}
          summary={`${target.tool} · ${verb} ${into} as ${target.runAs}`}
          actions={
            <>
              <Button type="button" disabled={run.isPending} onClick={() => run.start({ kind, name })}>
                <Icon name="play" />
                Run now
              </Button>
              {project.role === "owner" && (
                <>
                  <Link to={edit} params={path} className={buttonStyles("quiet")}>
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
                        Delete {kind}
                      </MenuItem>
                    </MenuContent>
                  </Menu>
                </>
              )}
            </>
          }
        />
      </div>
      {!target.canWrite && <NoWrite account={target.runAs} object={into} />}
      {!tool && (
        <Banner tone="warn" className="mb-0">
          {target.tool} is no longer among the platform’s tools for {kind}s.
        </Banner>
      )}
      <div className="grid items-start gap-8 xl:grid-cols-[minmax(0,1fr)_18rem]">
        <section className="flex min-w-0 flex-col gap-3">
          <h2 className="m-0">Runs</h2>
          <Runs kind={kind} name={name} />
        </section>
        <div className="flex flex-col gap-8">
          <section className="flex flex-col gap-4">
            <h2 className="m-0">Settings</h2>
            <Settings kind={kind} target={target} tool={tool} />
          </section>
          {shownParameters(target.parameters).length > 0 && (
            <section className="flex flex-col gap-4">
              <h2 className="m-0">Parameters</h2>
              <Properties>
                <ParameterProperties parameters={tool?.parameters} values={target.parameters} />
              </Properties>
            </section>
          )}
        </div>
      </div>
      {deleting && (
        <DeleteDialog
          submit={`Delete ${kind}`}
          name={name}
          title={`Delete ${name}?`}
          isPending={remove.isPending}
          error={remove.error}
          onDelete={remove.mutate}
          onClose={() => setDeleting(false)}
        >
          Its runs go with it. The tables it wrote stay. The name can be used again.
        </DeleteDialog>
      )}
    </div>
  );
}

function Runs({ kind, name }: { kind: TargetKind; name: string }) {
  const runs = useSuspenseInfiniteQuery(runsQuery(useProject().name, { kind, name }));
  const columns = useRunColumns();
  const all = runs.data.pages.flat();
  if (all.length === 0) return <EmptyState title="No runs yet">Run now starts one.</EmptyState>;
  return (
    <>
      <RunTable runs={all} columns={[columns.run, columns.state, columns.startedBy, columns.created, columns.took]} />
      <OlderRuns {...runs} />
    </>
  );
}

function Settings({ kind, target, tool }: { kind: TargetKind; target: Target; tool?: Tool }) {
  const params = { project: useProject().name };
  const { catalog, namespace } = target;
  const { data: namespaces } = useQuery(namespacesQuery(params.project, catalog));
  const into = `${catalog}.${namespace}`;
  return (
    <Properties>
      <Property label="Tool">
        {target.tool} {tool?.version}
      </Property>
      <Property
        label={TARGETS[kind].source}
        note={target.ref && `${target.ref}, ${target.path ? `in ${target.path}` : "at the root"}`}
      >
        <Link to="/p/$project/connections/$connection" params={{ ...params, connection: target.connection }}>
          {target.connection}
        </Link>
      </Property>
      <Property label="Into">
        {namespaces?.some(({ name }) => name === namespace) ? (
          <Link to="/p/$project/catalogs/$catalog/$namespace" params={{ ...params, catalog, namespace }}>
            {into}
          </Link>
        ) : (
          into
        )}
      </Property>
      <Property label="Runs as">{target.runAs}</Property>
      <Limit label="Memory" own={target.memory} default={tool?.memory} />
      <Limit label="Time limit" own={target.timeLimit} default={tool?.timeLimit} />
      <Property label="Changed">
        <time dateTime={target.changedAt}>{when(target.changedAt)}</time>
      </Property>
    </Properties>
  );
}

function Limit({ label, own, default: byDefault }: { label: string; own?: string; default?: string }) {
  return (
    <Property label={label} note={!own && byDefault && "The tool’s default"}>
      {own ?? byDefault ?? "The tool’s default"}
    </Property>
  );
}
