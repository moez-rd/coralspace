import { useQuery, useSuspenseQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import {
  type Connection,
  changeIngestion,
  changeTransformation,
  createIngestion,
  createTransformation,
  giveGrant,
  type Tool,
} from "#/api";
import { CreateCatalog } from "#/components/CatalogForm";
import { AddConnection } from "#/components/ConnectionForm";
import { CreateServiceAccount } from "#/components/CreateServiceAccount";
import { ErrorMessage } from "#/components/ErrorMessage";
import { FormPage, FormSection } from "#/components/FormPage";
import { MemoryInput } from "#/components/MemoryInput";
import { ParameterFields } from "#/components/ParameterFields";
import { PickerField } from "#/components/PickerField";
import { NoWrite, OwnersOnly, TargetNotFound } from "#/components/TargetNotices";
import { Autocomplete } from "#/components/ui/Autocomplete";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { Field, FieldRow } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { RadioCards } from "#/components/ui/RadioCards";
import { Select } from "#/components/ui/Select";
import {
  catalogsQuery,
  connectionsQuery,
  fieldError,
  formError,
  grantsQuery,
  namespacesQuery,
  projectMemoryQuery,
  refsQuery,
  serviceAccountsQuery,
  targetQuery,
  toolsQuery,
} from "#/lib/api.ts";
import { addressOf, CONNECTION_KINDS } from "#/lib/connections.ts";
import { mib } from "#/lib/memory.ts";
import { parameterFields, startValues, valuesToSend } from "#/lib/parameters.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { buttonStyles } from "#/lib/styles";
import { canWrite, type Destination, TARGETS, type Target, type TargetKind } from "#/lib/targets.ts";
import { toast } from "#/lib/toast";

const FIELDS = ["name", "tool", "connection", "ref", "path", "catalog", "namespace", "runAs", "memory", "timeLimit"];

export function NewTarget({
  kind,
  tool: name,
  destination,
}: {
  kind: TargetKind;
  tool: string;
  destination: Destination;
}) {
  const project = useProject();
  const { data: tools } = useSuspenseQuery(toolsQuery(project.name));
  const tool = tools.find((one) => one.kind === kind && one.name === name);
  if (project.role !== "owner") return <OwnersOnly kind={kind} />;
  if (!tool) {
    return (
      <div className="px-8 pt-10">
        <EmptyState
          title={`No tool ${name}`}
          action={
            <Link to={TARGETS[kind].tools} params={{ project: project.name }} className={buttonStyles("quiet")}>
              See the tools
            </Link>
          }
        >
          It is not among the tools for {kind}s.
        </EmptyState>
      </div>
    );
  }
  return <TargetForm key={name} kind={kind} tools={[tool]} destination={destination} />;
}

export function EditTarget({ kind, name }: { kind: TargetKind; name: string }) {
  const project = useProject();
  const { data } = useSuspenseQuery(targetQuery(project.name, kind, name));
  const { data: tools } = useSuspenseQuery(toolsQuery(project.name));
  // As it was when the form opened: once saved under a new name, nothing has the old one.
  const [saved] = useState(data);
  if (project.role !== "owner") return <OwnersOnly kind={kind} />;
  if (!saved) return <TargetNotFound kind={kind} />;
  return <TargetForm kind={kind} tools={tools.filter((tool) => tool.kind === kind)} saved={saved} />;
}

function TargetForm({
  kind,
  tools,
  saved,
  destination,
}: {
  kind: TargetKind;
  /** Those to pick from: for a new one, the one that was picked. */
  tools: Tool[];
  saved?: Target;
  destination?: Destination;
}) {
  const project = useProject();
  const navigate = useNavigate();
  const { data: connections } = useSuspenseQuery(connectionsQuery(project.name));
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  const { data: accounts } = useSuspenseQuery(serviceAccountsQuery(project.name));
  const { data: grants } = useSuspenseQuery(grantsQuery(project.name));
  const { data: ofProject } = useSuspenseQuery(projectMemoryQuery(project.name));

  const [typed, setTyped] = useState({
    name: saved?.name ?? "",
    tool: saved?.tool ?? tools[0]?.name ?? "",
    connection: saved?.connection,
    ref: saved?.ref ?? "",
    path: saved?.path ?? "",
    catalog: saved?.catalog ?? destination?.catalog,
    namespace: saved?.namespace ?? destination?.namespace ?? "",
    runAs: saved?.runAs,
    memory: saved?.memory ?? "",
    timeLimit: saved?.timeLimit ?? "",
  });
  const tool = tools.find(({ name }) => name === typed.tool);
  const [values, setValues] = useState(() => (tool ? startValues(tool.parameters, saved?.parameters) : {}));
  const [adding, setAdding] = useState<Connection["kind"] | "catalog" | "account">();
  const set = (change: Partial<typeof typed>) => setTyped((before) => ({ ...before, ...change }));

  const readable = connections.filter((one) => tool?.connectionKinds.includes(one.kind));
  const connection = readable.find(({ name }) => name === typed.connection) ?? readable[0];
  const catalog = typed.catalog ?? catalogs[0]?.name ?? "";
  const runAs = typed.runAs ?? accounts.find(({ enabled }) => enabled)?.name ?? "";
  const account = accounts.find(({ name }) => name === runAs);
  const into = `${catalog}.${typed.namespace}`;

  const { data: namespaces } = useQuery({
    ...namespacesQuery(project.name, catalog),
    enabled: catalogs.some(({ name }) => name === catalog),
  });
  const refs = useQuery({
    ...refsQuery(project.name, connection?.name ?? ""),
    enabled: kind === "transformation" && connection !== undefined,
  });

  const { many, list, page, tools: toolsPage } = TARGETS[kind];
  const params = { project: project.name };
  const save = useProjectChange(
    async (): Promise<{ data: Target }> => {
      const { name, ref, path, namespace, memory, timeLimit } = typed;
      const body = {
        name,
        tool: typed.tool,
        connection: connection?.name ?? "",
        catalog,
        namespace,
        runAs,
        parameters: tool ? valuesToSend(tool.parameters, values) : {},
        memory: memory || undefined,
        timeLimit: timeLimit || undefined,
      };
      if (kind === "ingestion") {
        return saved
          ? changeIngestion({ path: { ...params, name: saved.name }, body })
          : createIngestion({ path: params, body });
      }
      const withCode = { ...body, ref, path: path || undefined };
      return saved
        ? changeTransformation({ path: { ...params, name: saved.name }, body: withCode })
        : createTransformation({ path: params, body: withCode });
    },
    ({ data }) => {
      toast.add({ title: `${saved ? "Saved" : "Created"} ${data.name}.` });
      void navigate({ to: page, params: { ...params, name: data.name } });
    },
  );
  const give = useProjectChange(
    (id: string) =>
      giveGrant({
        path: params,
        body: { principal: { kind: "service_account", id }, level: "write", object: into },
      }),
    ({ data }) => toast.add({ title: `${data.principal.name} now has write on ${data.object}.` }),
  );
  const error = (field: string) => fieldError(save.error, field);
  const shown = [...FIELDS, ...(tool ? parameterFields(tool.parameters).map(({ name }) => `parameters.${name}`) : [])];

  return (
    <>
      <FormPage
        breadcrumb={[
          { label: project.displayName, to: "/p/$project", params },
          { label: many, to: list, params },
          ...(saved
            ? [{ label: saved.name, to: page, params: { ...params, name: saved.name } }, { label: "Edit" }]
            : [{ label: `Create ${kind}`, to: toolsPage, params }, { label: typed.tool }]),
        ]}
        title={saved ? `Edit ${saved.name}` : `Create ${kind}`}
        summary={
          !saved &&
          tool && (
            <>
              {tool.name} {tool.version} ·{" "}
              <Link to={toolsPage} params={params} search={destination}>
                Change tool
              </Link>
            </>
          )
        }
        submit={saved ? "Save" : `Create ${kind}`}
        pending={saved ? "Saving…" : "Creating…"}
        isPending={save.isPending}
        error={formError(save.error, shown)}
        cancel={saved ? { to: page, params: { ...params, name: saved.name } } : { to: list, params }}
        note={saved && "A change counts from the next run."}
        onSubmit={() => save.mutate()}
      >
        <FormSection title={saved ? "1. Name and tool" : "1. Name"}>
          <Field
            label="Name"
            hint="Lowercase letters, digits and _. Unique among the project’s ingestions and transformations."
            error={error("name")}
          >
            <Input
              required
              autoComplete="off"
              pattern="[a-z][a-z0-9_]*"
              title="Use lowercase letters, digits and _, starting with a letter."
              maxLength={40}
              value={typed.name}
              onChange={(event) => set({ name: event.target.value })}
            />
          </Field>
          {saved && (
            <>
              {!tool && (
                <Banner tone="warn" className="mb-0">
                  {saved.tool} is no longer among the tools. Pick another to save a change.
                </Banner>
              )}
              <RadioCards
                label="Tool"
                columns={2}
                value={typed.tool}
                onValueChange={(name) => {
                  const next = tools.find((one) => one.name === name);
                  set({ tool: name });
                  if (next) setValues(startValues(next.parameters, name === saved.tool ? saved.parameters : undefined));
                }}
                options={tools.map(({ name, version, description }) => ({
                  value: name,
                  title: `${name} ${version}`,
                  hint: description,
                }))}
              />
              <ErrorMessage error={error("tool")} />
            </>
          )}
        </FormSection>

        <FormSection title={kind === "ingestion" ? "2. Source" : "2. Code"}>
          <PickerField
            label="Connection"
            hint={kind === "ingestion" ? "Where the data comes from." : "The Git repository with the dbt project."}
            error={error("connection")}
            create={(tool?.connectionKinds ?? []).map((one, _, kinds) => ({
              label: kinds.length === 1 ? "Add connection" : `Add ${titleOf(one)} connection`,
              onClick: () => setAdding(one),
            }))}
          >
            <Select
              value={connection?.name ?? ""}
              onValueChange={(name) => set({ connection: name, ref: "" })}
              options={readable.map((one) => ({ value: one.name, label: one.name, detail: addressOf(one) }))}
              placeholder="No connection yet"
            />
          </PickerField>
          {kind === "transformation" && (
            <FieldRow>
              <Field
                label="Branch or tag"
                hint="Each run takes its newest commit."
                error={error("ref") ?? refs.error?.message}
              >
                <Select
                  value={typed.ref}
                  onValueChange={(ref) => set({ ref })}
                  placeholder={refs.isLoading ? "Listing…" : "Pick a branch or tag"}
                  options={
                    refs.data?.map((ref) => ({ value: ref.name, label: ref.name, detail: ref.kind })) ??
                    // Until the list is here, or when it cannot be read.
                    (typed.ref ? [{ value: typed.ref, label: typed.ref }] : [])
                  }
                />
              </Field>
              <Field
                label="Path"
                optional
                hint="Of the dbt project in the repository. Empty for its root."
                error={error("path")}
              >
                <Input
                  autoComplete="off"
                  maxLength={1000}
                  value={typed.path}
                  onChange={(event) => set({ path: event.target.value })}
                />
              </Field>
            </FieldRow>
          )}
        </FormSection>

        <FormSection title="3. Destination">
          <FieldRow>
            <PickerField
              label="Catalog"
              error={error("catalog")}
              create={[{ label: "Create catalog", onClick: () => setAdding("catalog") }]}
            >
              <Select
                value={catalog}
                onValueChange={(name) => set({ catalog: name })}
                options={catalogs.map(({ name }) => ({ value: name, label: name }))}
                placeholder="No catalog yet"
              />
            </PickerField>
            <Field
              label="Namespace"
              hint="Pick one, or name a new one: the first run makes it."
              error={error("namespace")}
            >
              <Autocomplete
                required
                pattern="[a-z0-9_]+"
                title="Use lowercase letters, digits and _."
                maxLength={128}
                items={(namespaces ?? []).map(({ name }) => name)}
                value={typed.namespace}
                onValueChange={(namespace) => set({ namespace })}
              />
            </Field>
          </FieldRow>
          <PickerField
            label="Runs as"
            hint="The service account that runs act as: its grants decide what they may read and write."
            error={error("runAs")}
            create={[{ label: "Create service account", onClick: () => setAdding("account") }]}
          >
            <Select
              value={runAs}
              onValueChange={(name) => set({ runAs: name })}
              options={accounts.map(({ name, enabled }) => ({
                value: name,
                label: name,
                detail: enabled ? undefined : "disabled",
              }))}
              placeholder="No service account yet"
            />
          </PickerField>
          {account && catalog && typed.namespace && !canWrite(grants, account.id, into) && (
            <NoWrite account={runAs} object={into}>
              <Button type="button" variant="link" disabled={give.isPending} onClick={() => give.mutate(account.id)}>
                Give {runAs} write on {into}
              </Button>
              <ErrorMessage error={give.error} />
            </NoWrite>
          )}
          {account && !account.enabled && (
            <Banner tone="warn" className="mb-0">
              {runAs} is disabled: its runs fail until it is enabled.
            </Banner>
          )}
        </FormSection>

        {tool && (
          <FormSection title="4. Parameters">
            <ParameterFields
              key={tool.name}
              parameters={tool.parameters}
              values={values}
              onChange={setValues}
              error={(name) => error(`parameters.${name}`)}
            />
            <FieldRow>
              <Field
                label="Memory"
                optional
                hint={`Default ${tool.memory}; at most ${
                  mib(ofProject.quota) < mib(tool.maxMemory)
                    ? `${ofProject.quota}, the project’s memory quota`
                    : tool.maxMemory
                }.`}
                error={error("memory")}
              >
                <MemoryInput fallback={tool.memory} value={typed.memory} onValueChange={(memory) => set({ memory })} />
              </Field>
              <Field
                label="Time limit"
                optional
                hint={`Default ${tool.timeLimit}; at most ${tool.maxTimeLimit}.`}
                error={error("timeLimit")}
              >
                <Input
                  autoComplete="off"
                  placeholder={tool.timeLimit}
                  value={typed.timeLimit}
                  onChange={(event) => set({ timeLimit: event.target.value })}
                />
              </Field>
            </FieldRow>
          </FormSection>
        )}
      </FormPage>
      {(adding === "postgres" || adding === "git") && (
        <AddConnection
          kind={adding}
          onAdded={({ name }) => set({ connection: name, ref: "" })}
          onClose={() => setAdding(undefined)}
        />
      )}
      {adding === "catalog" && (
        <CreateCatalog onCreated={({ name }) => set({ catalog: name })} onClose={() => setAdding(undefined)} />
      )}
      {adding === "account" && (
        <CreateServiceAccount onCreated={({ name }) => set({ runAs: name })} onClose={() => setAdding(undefined)} />
      )}
    </>
  );
}

function titleOf(kind: Connection["kind"]) {
  return CONNECTION_KINDS.find((one) => one.kind === kind)?.title;
}
