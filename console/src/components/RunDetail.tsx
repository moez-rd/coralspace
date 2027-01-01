import { useMutation, useQuery, useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { type ReactNode, useEffect, useState } from "react";
import { cancelRun, type Run, type RunEvent } from "#/api";
import { Icon } from "#/components/Icon";
import { PageHeader } from "#/components/PageHeader";
import { ParameterProperties } from "#/components/ParameterProperties";
import { RunEvents } from "#/components/RunEvents";
import { RunLog } from "#/components/RunLog";
import { StateBadge } from "#/components/RunState";
import { TargetLink } from "#/components/TargetLink";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { PageTabList, PageTabPanel, PageTabs } from "#/components/ui/PageTabs";
import { Properties, Property } from "#/components/ui/Properties";
import { connectionsQuery, namespacesQuery, projectMemoryQuery, runQuery, toolsQuery } from "#/lib/api.ts";
import { cn } from "#/lib/cn";
import { followToTheEnd } from "#/lib/followRun.ts";
import { ago, when } from "#/lib/format.ts";
import { useProject } from "#/lib/project.ts";
import { explain, isActive, REASONS, took } from "#/lib/runs.ts";
import { useRunAgain } from "#/lib/startRun.ts";
import { toast } from "#/lib/toast";

export function RunDetail({ number }: { number: number }) {
  const project = useProject();
  const { data: run } = useSuspenseQuery(runQuery(project.name, number));
  if (!run) {
    return (
      <div className="px-8 pt-10">
        <EmptyState title="Run not found">A run goes when its ingestion or its transformation is deleted.</EmptyState>
      </div>
    );
  }
  return <FoundRun run={run} />;
}

interface Output {
  events: RunEvent[];
  log: string;
}

const NO_OUTPUT: Output = { events: [], log: "" };

/** The run's events and log, as they come. The run itself changes in the query that the page reads. */
function useOutput(project: string, number: number) {
  const queryClient = useQueryClient();
  const [output, setOutput] = useState(NO_OUTPUT);
  const [error, setError] = useState<Error>();
  useEffect(() => {
    const leaving = new AbortController();
    setOutput(NO_OUTPUT);
    followToTheEnd({ project, run: number }, leaving.signal, ({ run, events = [], log = "" }) => {
      if (run) queryClient.setQueryData(runQuery(project, number).queryKey, run);
      if (events.length > 0 || log) {
        setOutput((before) => ({ events: [...before.events, ...events], log: before.log + log }));
      }
    }).catch(setError);
    return () => leaving.abort();
  }, [queryClient, project, number]);
  if (error) throw error;
  return output;
}

function FoundRun({ run }: { run: Run }) {
  const project = useProject();
  const { events, log } = useOutput(project.name, run.number);
  const hasResult = run.result !== undefined || run.resultCut;
  const [tab, setTab] = useState(hasResult ? "result" : "events");
  const params = { project: project.name };
  return (
    <PageTabs
      value={tab}
      onChange={setTab}
      className={cn("flex flex-col gap-5 px-8 pt-6", tab === "log" ? "h-dvh pb-6" : "pb-12")}
    >
      <div className="-mx-8 flex flex-col gap-3 border-border border-b px-8">
        <PageHeader
          breadcrumb={[
            { label: project.displayName, to: "/p/$project", params },
            { label: "Runs", to: "/p/$project/runs", params },
            { label: `#${run.number}` },
          ]}
          title={`Run #${run.number}`}
          badge={<StateBadge run={run} />}
          summary={
            <>
              <TargetLink {...run.target} /> · {run.tool} {run.toolVersion} · into {run.catalog}.{run.namespace} ·
              started by {run.startedBy} {ago(run.createdAt)}
            </>
          }
          actions={isActive(run) ? <Cancel run={run} /> : <RunAgain number={run.number} />}
        />
        <PageTabList
          label="Run"
          tabs={[
            ...(hasResult ? [{ value: "result", label: "Result" }] : []),
            { value: "events", label: "Events", count: events.length || undefined },
            { value: "log", label: "Log" },
          ]}
        />
      </div>
      <Status run={run} />
      <div
        className={cn(
          "grid gap-8 xl:grid-cols-[minmax(0,1fr)_18rem]",
          tab === "log" ? "min-h-48 flex-1 grid-rows-[minmax(0,1fr)]" : "items-start",
        )}
      >
        <div className="flex min-h-0 min-w-0 flex-col">
          {hasResult && (
            <PageTabPanel value="result">
              <Result run={run} />
            </PageTabPanel>
          )}
          <PageTabPanel value="events">
            <RunEvents events={events} cut={run.eventsCut} active={isActive(run)} />
          </PageTabPanel>
          <PageTabPanel value="log" className="flex min-h-0 flex-1 flex-col gap-3">
            <RunLog log={log} cut={run.logCut} active={isActive(run)} />
          </PageTabPanel>
        </div>
        {/* On a narrow window it would take the height that the log fills. */}
        <aside
          aria-label="Settings and times"
          className={cn("flex flex-col gap-8", tab === "log" && "min-h-0 overflow-y-auto max-xl:hidden")}
        >
          <Settings run={run} />
          <Times run={run} />
        </aside>
      </div>
    </PageTabs>
  );
}

function Cancel({ run }: { run: Run }) {
  const { name: project } = useProject();
  const queryClient = useQueryClient();
  const cancel = useMutation({
    mutationFn: async () => (await cancelRun({ path: { project, run: run.number } })).data,
    onSuccess: (cancelled) => queryClient.setQueryData(runQuery(project, run.number).queryKey, cancelled),
    onError: ({ message }) => toast.add({ type: "error", title: message }),
  });
  return (
    <Button
      type="button"
      variant="danger"
      disabled={cancel.isPending || run.cancelRequested}
      onClick={() => cancel.mutate()}
    >
      <Icon name="stop" />
      {cancel.isPending || run.cancelRequested ? "Cancelling…" : "Cancel"}
    </Button>
  );
}

function RunAgain({ number }: { number: number }) {
  const { start, isPending } = useRunAgain();
  return (
    <Button type="button" disabled={isPending} onClick={() => start(number)}>
      <Icon name="refresh" />
      Run again
    </Button>
  );
}

function Status({ run }: { run: Run }) {
  if (run.state === "queued") return <Waiting run={run} />;
  if (run.state === "running" && run.cancelRequested) {
    return (
      <Banner tone="warn" role="status" className="mb-0" title="Cancelling">
        Stopping the run. Tables keep what it already wrote.
      </Banner>
    );
  }
  if (run.state === "cancelled") {
    return (
      <Banner tone="info" role="status" className="mb-0" title="Cancelled">
        {run.startedAt ? "Tables keep what it wrote before it stopped." : "It never started."}
      </Banner>
    );
  }
  if (run.reason) {
    return (
      <Banner tone="fail" role="status" className="mb-0" title={`Failed: ${REASONS[run.reason]}`}>
        {explain(run)}
        {run.error && <p className="mt-1 mb-0 whitespace-pre-wrap wrap-anywhere">{run.error}</p>}
      </Banner>
    );
  }
  return null;
}

function Waiting({ run: { waitsFor, target, memory } }: { run: Run }) {
  const { name: project } = useProject();
  const { data: ofProject } = useQuery(projectMemoryQuery(project));
  if (waitsFor?.for === "run") {
    const before = String(waitsFor.run);
    return (
      <Banner tone="info" role="status" className="mb-0" title={`Waiting for run #${before}`}>
        {target.name} runs one at a time. This starts after{" "}
        <Link to="/p/$project/runs/$run" params={{ project, run: before }}>
          run #{before}
        </Link>{" "}
        has ended.
      </Banner>
    );
  }
  if (waitsFor?.for === "memory") {
    return (
      <Banner tone="info" role="status" className="mb-0" title="Waiting for memory">
        It takes {memory}. {ofProject && `The project’s runs take ${ofProject.inUse} of its ${ofProject.quota} now. `}
        It starts once it fits, after the runs that waited before it.
      </Banner>
    );
  }
  return (
    <Banner tone="info" role="status" className="mb-0" title="Waiting">
      It starts in a moment.
    </Banner>
  );
}

function Result({ run }: { run: Run }) {
  if (run.resultCut) return <p className="m-0 text-muted">The result was larger than 64 KB, so it was not kept.</p>;
  return (
    <pre className="m-0 whitespace-pre-wrap rounded-md border border-border bg-code-bg p-3 font-mono text-code wrap-anywhere">
      {JSON.stringify(run.result, null, 2)}
    </pre>
  );
}

function Settings({ run }: { run: Run }) {
  const params = { project: useProject().name };
  const { data: tools } = useSuspenseQuery(toolsQuery(params.project));
  const { data: connections } = useSuspenseQuery(connectionsQuery(params.project));
  const { catalog, namespace, connection } = run;
  const { data: namespaces } = useQuery(namespacesQuery(params.project, catalog));
  const tool = tools.find(({ kind, name }) => kind === run.target.kind && name === run.tool);
  const into = `${catalog}.${namespace}`;
  return (
    <AsideSection title="Run settings">
      <p className="-mt-2 mb-0 text-muted text-sm">
        Fixed when the run was made: a change to {run.target.name} counts from its next run.
      </p>
      <Properties>
        <Property label="Tool">
          {run.tool} {run.toolVersion}
        </Property>
        <Property label="Connection" note={run.ref && `${run.ref}, ${run.path ? `in ${run.path}` : "at the root"}`}>
          {connections.some(({ name }) => name === connection) ? (
            <Link to="/p/$project/connections/$connection" params={{ ...params, connection }}>
              {connection}
            </Link>
          ) : (
            connection
          )}
        </Property>
        <Property label="Writes into">
          {namespaces?.some(({ name }) => name === namespace) ? (
            <Link to="/p/$project/catalogs/$catalog/$namespace" params={{ ...params, catalog, namespace }}>
              {into}
            </Link>
          ) : (
            into
          )}
        </Property>
        <Property label="Runs as">{run.runAs}</Property>
        <ParameterProperties parameters={tool?.parameters} values={run.parameters} />
        <Property label="Limits">
          {run.memory} · {run.timeLimit}
        </Property>
      </Properties>
    </AsideSection>
  );
}

function Times({ run }: { run: Run }) {
  return (
    <AsideSection title="Times">
      <Properties>
        <Property label="Created">
          <time dateTime={run.createdAt}>{when(run.createdAt)}</time>
        </Property>
        <Property label="Started">
          {run.startedAt ? <time dateTime={run.startedAt}>{when(run.startedAt)}</time> : "—"}
        </Property>
        <Property label="Ended" note={run.startedAt && run.endedAt && `after ${took(run)}`}>
          {run.endedAt ? <time dateTime={run.endedAt}>{when(run.endedAt)}</time> : "—"}
        </Property>
      </Properties>
    </AsideSection>
  );
}

function AsideSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-4">
      <h2 className="m-0">{title}</h2>
      {children}
    </section>
  );
}
