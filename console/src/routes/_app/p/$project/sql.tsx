import { createFileRoute } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { runSql, type SqlResult } from "#/api";
import { Explorer } from "#/components/Explorer";
import { Icon } from "#/components/Icon";
import { PageHeader } from "#/components/PageHeader";
import { QueryFailure } from "#/components/QueryFailure";
import { QueryResult } from "#/components/QueryResult";
import { SplitRows } from "#/components/SplitRows";
import { NameTargetLine, SqlCatalog } from "#/components/SqlCatalog";
import { SqlEditor } from "#/components/SqlEditor";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { Select } from "#/components/ui/Select";
import { catalogsQuery } from "#/lib/api.ts";
import { count, preciseDuration } from "#/lib/format.ts";
import { createNameTarget } from "#/lib/nameTarget.ts";
import { useProject } from "#/lib/project.ts";
import { loadDraft, ROW_LIMITS, type RowLimit, saveDraft } from "#/lib/sql.ts";

export const Route = createFileRoute("/_app/p/$project/sql")({
  validateSearch: ({ q }: Record<string, unknown>): { q?: string } => (typeof q === "string" ? { q } : {}),
  loader: ({ context, params }) => context.queryClient.fetchQuery(catalogsQuery(params.project)),
  component: Sql,
});

type State =
  | { kind: "idle" }
  | { kind: "running"; since: number }
  | { kind: "done"; result: SqlResult }
  | { kind: "failed"; error: Error; ms: number };

function Sql() {
  const project = useProject();
  const navigate = Route.useNavigate();
  const { q } = Route.useSearch();
  const [sql, setSql] = useState(() => loadDraft(project.name));
  const [rowLimit, setRowLimit] = useState<RowLimit>(1000);
  const [state, setState] = useState<State>({ kind: "idle" });
  const [target] = useState(createNameTarget);
  const running = useRef<AbortController>(null);

  // SQL of a link takes the place of what was here, which an undo in the editor brings back. The address lets go of it,
  // or a reload would put it over what was typed since.
  useEffect(() => {
    if (q === undefined) return;
    setSql(q);
    saveDraft(project.name, q);
    void navigate({ search: {}, replace: true });
  }, [q, project.name, navigate]);
  useEffect(() => () => running.current?.abort(), []);

  function change(next: string) {
    setSql(next);
    saveDraft(project.name, next);
  }

  async function run() {
    if (state.kind === "running" || sql.trim() === "") return;
    const request = new AbortController();
    running.current = request;
    const since = performance.now();
    setState({ kind: "running", since });
    try {
      const { data } = await runSql({
        path: { project: project.name },
        body: { sql, rowLimit },
        signal: request.signal,
      });
      setState({ kind: "done", result: data });
    } catch (error) {
      setState(
        request.signal.aborted
          ? { kind: "idle" }
          : { kind: "failed", error: error as Error, ms: performance.now() - since },
      );
    }
  }

  return (
    <div className="flex h-dvh flex-col">
      <div className="border-border border-b px-8 pt-6 pb-4">
        <PageHeader
          breadcrumb={[
            { label: project.displayName, to: "/p/$project", params: { project: project.name } },
            { label: "SQL" },
          ]}
          title="SQL"
        />
      </div>
      <Explorer
        name="sql"
        title="Catalog"
        panel={<SqlCatalog target={target} onQuery={change} />}
        footer={<NameTargetLine target={target} />}
        onPanelFocusChange={target.setPanelFocused}
      >
        <div className="flex flex-wrap items-center gap-3 border-border border-b px-4 py-2">
          {state.kind === "running" ? (
            <Button type="button" variant="danger" onClick={() => running.current?.abort()}>
              <Icon name="stop" />
              Cancel
            </Button>
          ) : (
            <Button type="button" onClick={() => void run()} disabled={sql.trim() === ""} title="Ctrl+Enter">
              <Icon name="play" />
              Run
            </Button>
          )}
          <span className="flex items-center gap-2 text-muted text-sm">
            <span aria-hidden="true">Row limit</span>
            <Select
              size="sm"
              aria-label="Row limit"
              value={String(rowLimit)}
              onValueChange={(chosen) => setRowLimit(ROW_LIMITS.find((limit) => String(limit) === chosen) ?? rowLimit)}
              options={ROW_LIMITS.map((limit) => ({ value: String(limit), label: count(limit) }))}
            />
          </span>
          {state.kind === "running" && <Elapsed since={state.since} />}
        </div>
        <SplitRows
          name="sql"
          label="Resize results"
          top={<SqlEditor value={sql} onChange={change} onRun={() => void run()} label="SQL" target={target} />}
        >
          {state.kind === "idle" && (
            <div className="p-6">
              <EmptyState title="No results yet">Run a query: Ctrl+Enter in the editor.</EmptyState>
            </div>
          )}
          {state.kind === "running" && <p className="m-0 p-6 text-muted">Waiting for the rows…</p>}
          {state.kind === "failed" && (
            <div className="p-4">
              <QueryFailure error={state.error} />
              <p className="m-0 text-muted text-sm">After {preciseDuration(state.ms)}.</p>
            </div>
          )}
          {state.kind === "done" && <QueryResult result={state.result} />}
        </SplitRows>
      </Explorer>
    </div>
  );
}

function Elapsed({ since }: { since: number }) {
  const [now, setNow] = useState(since);
  useEffect(() => {
    const timer = setInterval(() => setNow(performance.now()), 100);
    return () => clearInterval(timer);
  }, []);
  return (
    <span className="ml-auto text-muted text-sm tabular-nums">
      <span role="status">Running…</span> {preciseDuration(now - since)}
    </span>
  );
}
