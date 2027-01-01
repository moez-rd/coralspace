import { useMutation, useQueryClient } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { type FormEvent, useState } from "react";
import { changeProject } from "#/api";
import { ErrorMessage } from "#/components/ErrorMessage";
import { PageHeader } from "#/components/PageHeader";
import { ProjectMemory } from "#/components/ProjectMemory";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { Card } from "#/components/ui/Card";
import { Field } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { fieldError, formError, meQuery, projectMemoryQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/p/$project/settings")({
  loader: ({ context, params }) => context.queryClient.fetchQuery(projectMemoryQuery(params.project)),
  component: Settings,
});

function Settings() {
  const project = useProject();
  return (
    <div className="mx-auto flex w-full max-w-[784px] flex-col gap-6 px-8 pt-6 pb-12">
      <PageHeader
        breadcrumb={[
          { label: project.displayName, to: "/p/$project", params: { project: project.name } },
          { label: "Settings" },
        ]}
        title="Settings"
      />
      {project.role === "owner" ? (
        <DisplayNameForm />
      ) : (
        <Banner tone="info" className="mb-0">
          Only owners change the settings of a project.
        </Banner>
      )}
      <ProjectMemory />
    </div>
  );
}

function DisplayNameForm() {
  const project = useProject();
  const queryClient = useQueryClient();
  const [displayName, setDisplayName] = useState(project.displayName);
  const change = useMutation({
    mutationFn: () => changeProject({ path: { project: project.name }, body: { displayName } }),
    onSuccess: async ({ data }) => {
      await queryClient.invalidateQueries({ queryKey: meQuery.queryKey });
      setDisplayName(data.displayName);
      toast.add({ title: "Display name changed." });
    },
  });
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    change.mutate();
  }
  return (
    <Card as="form" className="mt-0" onSubmit={submit}>
      <h2>Display name</h2>
      <p className="text-muted">
        What the console shows. The project’s name, <strong className="text-text">{project.name}</strong>, stays:
        clients use it.
      </p>
      <Field label="Display name" hint="1 to 80 characters." error={fieldError(change.error, "displayName")}>
        <Input required value={displayName} onChange={(event) => setDisplayName(event.target.value)} />
      </Field>
      <ErrorMessage error={formError(change.error, ["displayName"])} />
      <Button type="submit" disabled={change.isPending}>
        {change.isPending ? "Saving…" : "Save"}
      </Button>
    </Card>
  );
}
