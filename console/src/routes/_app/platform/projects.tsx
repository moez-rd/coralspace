import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import { addProjectOwner, changeMemoryQuota, createProject, deleteProject, type PlatformProject } from "#/api";
import { DeleteDialog } from "#/components/DeleteDialog";
import { DialogForm } from "#/components/DialogForm";
import { Icon } from "#/components/Icon";
import { ListPage } from "#/components/ListPage";
import { MemoryInput } from "#/components/MemoryInput";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { Dialog, DialogContent } from "#/components/ui/Dialog";
import { EmptyState } from "#/components/ui/EmptyState";
import { Field } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from "#/components/ui/Menu";
import { Meter } from "#/components/ui/Meter";
import { fieldError, formError, platformMemoryQuery, platformProjectsQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { mib } from "#/lib/memory.ts";
import { bothNames, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/platform/projects")({
  loader: ({ context: { queryClient } }) =>
    Promise.all([queryClient.fetchQuery(platformProjectsQuery), queryClient.fetchQuery(platformMemoryQuery)]),
  component: PlatformProjects,
});

type Open = { dialog: "create" } | { dialog: "quota" | "add-owner" | "delete"; project: PlatformProject };

function PlatformProjects() {
  const { data: projects } = useSuspenseQuery(platformProjectsQuery);
  const [open, setOpen] = useState<Open>();
  const close = () => setOpen(undefined);
  return (
    <ListPage
      breadcrumb={[{ label: "Platform" }, { label: "Projects" }]}
      title="Projects"
      action={
        <Button type="button" onClick={() => setOpen({ dialog: "create" })}>
          <Icon name="plus" />
          Create project
        </Button>
      }
      banner={
        <>
          <Banner tone="info" className="mb-0">
            As a platform admin you create projects, name their owners and give them memory for runs. What a project
            holds is its owners’: you see it only if they add you.
          </Banner>
          <GivenMemory />
        </>
      }
      noun={["project", "projects"]}
      rows={projects}
      rowKey={(project) => project.name}
      filterText={({ name, displayName, owners }) =>
        [name, displayName, ...owners.flatMap((owner) => [owner.name, owner.email])].join("\n")
      }
      columns={[
        {
          header: "Project",
          sortValue: (project) => project.displayName,
          cell: (project) => (
            <>
              <div>{project.displayName}</div>
              <div className="font-normal text-muted text-sm">{project.name}</div>
            </>
          ),
        },
        {
          header: "Owners",
          cell: (project) => (
            <ul className="m-0 list-none p-0">
              {project.owners.map((owner) => (
                <li key={owner.email}>
                  {owner.name} <span className="text-muted text-sm">{owner.email}</span>
                </li>
              ))}
            </ul>
          ),
        },
        {
          header: "Memory quota",
          sortValue: (project) => mib(project.memoryQuota),
          cell: (project) => project.memoryQuota,
        },
        {
          header: "Created",
          sortValue: (project) => Date.parse(project.createdAt),
          cell: (project) => <time dateTime={project.createdAt}>{when(project.createdAt)}</time>,
        },
      ]}
      rowActions={(project) => (
        <Menu>
          <MenuTrigger
            render={
              <Button
                type="button"
                variant="quiet"
                size="sm"
                iconOnly
                aria-label={`Actions for ${bothNames(project)}`}
              />
            }
          >
            <Icon name="more" />
          </MenuTrigger>
          <MenuContent align="end">
            <MenuItem onClick={() => setOpen({ dialog: "quota", project })}>
              <Icon name="rename" />
              Change memory quota
            </MenuItem>
            <MenuItem onClick={() => setOpen({ dialog: "add-owner", project })}>
              <Icon name="person" />
              Add owner
            </MenuItem>
            <MenuSeparator />
            <MenuItem
              className="text-danger data-[highlighted]:text-danger"
              onClick={() => setOpen({ dialog: "delete", project })}
            >
              <Icon name="delete" />
              Delete project
            </MenuItem>
          </MenuContent>
        </Menu>
      )}
      empty={<EmptyState title="No projects">Create the first one and name its owner.</EmptyState>}
    >
      {open?.dialog === "create" && <CreateProject onClose={close} />}
      {open?.dialog === "quota" && <ChangeQuota project={open.project} onClose={close} />}
      {open?.dialog === "add-owner" && <AddOwner project={open.project} onClose={close} />}
      {open?.dialog === "delete" && <DeleteProject project={open.project} onClose={close} />}
    </ListPage>
  );
}

function GivenMemory() {
  const { data: memory } = useSuspenseQuery(platformMemoryQuery);
  return (
    <>
      {memory.over && (
        <Banner tone="warn" className="mb-0" title="More memory is given than there is">
          The projects have {memory.over} more than the {memory.total} that the operator sets aside for runs, so runs
          may wait although they fit in their quota. Lower some quotas: until they fit, none can grow.
        </Banner>
      )}
      <Meter
        label="Memory given to projects"
        value={mib(memory.given)}
        max={mib(memory.total)}
        className="w-96 max-w-full"
      >
        {memory.given} of {memory.total} · {memory.left} left
      </Meter>
    </>
  );
}

function ChangeQuota({ project, onClose }: { project: PlatformProject; onClose: () => void }) {
  const { data: memory } = useSuspenseQuery(platformMemoryQuery);
  const [memoryQuota, setMemoryQuota] = useState(project.memoryQuota);
  const change = useProjectChange(
    () => changeMemoryQuota({ path: { project: project.name }, body: { memoryQuota } }),
    ({ data }) => {
      toast.add({ title: `${bothNames(data)} now has ${data.memoryQuota}.` });
      onClose();
    },
  );
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        title={`Memory quota of ${bothNames(project)}`}
        description="What its running runs may take together. A lower quota stops none of them, but queued runs that take more than it fail."
      >
        <DialogForm
          submit="Save"
          pending="Saving…"
          isPending={change.isPending}
          error={formError(change.error, ["memoryQuota"])}
          onSubmit={change.mutate}
        >
          <Field
            label="Memory quota"
            hint={`Now ${project.memoryQuota}; ${memory.left} is left to give. With 0 it runs nothing.`}
            error={fieldError(change.error, "memoryQuota")}
          >
            <MemoryInput required value={memoryQuota} onValueChange={setMemoryQuota} />
          </Field>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}

function CreateProject({ onClose }: { onClose: () => void }) {
  const [name, setName] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [ownerEmail, setOwnerEmail] = useState("");
  const [memoryQuota, setMemoryQuota] = useState("");
  const { data: memory } = useSuspenseQuery(platformMemoryQuery);
  const create = useProjectChange(
    () => createProject({ body: { name, displayName, ownerEmail, memoryQuota } }),
    ({ data }) => {
      toast.add({ title: `Created ${bothNames(data)}.` });
      onClose();
    },
  );
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent title="Create project">
        <DialogForm
          submit="Create project"
          pending="Creating…"
          isPending={create.isPending}
          error={formError(create.error, ["name", "displayName", "ownerEmail", "memoryQuota"])}
          onSubmit={create.mutate}
        >
          <Field
            label="Name"
            hint="Clients use it, and it cannot change. Lowercase letters, digits and _."
            error={fieldError(create.error, "name")}
          >
            <Input required autoComplete="off" value={name} onChange={(event) => setName(event.target.value)} />
          </Field>
          <Field
            label="Display name"
            optional
            hint="What the console shows. The project’s owners can change it."
            error={fieldError(create.error, "displayName")}
          >
            <Input
              autoComplete="off"
              placeholder={name}
              value={displayName}
              onChange={(event) => setDisplayName(event.target.value)}
            />
          </Field>
          <Field
            label="First owner’s email"
            hint="The owner must have signed in once."
            error={fieldError(create.error, "ownerEmail")}
          >
            <Input
              required
              type="email"
              autoComplete="off"
              value={ownerEmail}
              onChange={(event) => setOwnerEmail(event.target.value)}
            />
          </Field>
          <Field
            label="Memory quota"
            hint={`What its running runs may take together; ${memory.left} is left to give. With 0 it runs nothing.`}
            error={fieldError(create.error, "memoryQuota")}
          >
            <MemoryInput required value={memoryQuota} onValueChange={setMemoryQuota} />
          </Field>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}

function AddOwner({ project, onClose }: { project: PlatformProject; onClose: () => void }) {
  const [ownerEmail, setOwnerEmail] = useState("");
  const add = useProjectChange(
    () => addProjectOwner({ path: { project: project.name }, body: { ownerEmail } }),
    ({ data }) => {
      toast.add({ title: `${data.name} is now an owner of ${bothNames(project)}.` });
      onClose();
    },
  );
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        title={`Add an owner to ${bothNames(project)}`}
        description="For a project whose owners have left. A member becomes an owner."
      >
        <DialogForm
          submit="Add owner"
          pending="Adding…"
          isPending={add.isPending}
          error={formError(add.error, ["ownerEmail"])}
          onSubmit={add.mutate}
        >
          <Field label="Email" hint="The owner must have signed in once." error={fieldError(add.error, "ownerEmail")}>
            <Input
              required
              type="email"
              autoComplete="off"
              value={ownerEmail}
              onChange={(event) => setOwnerEmail(event.target.value)}
            />
          </Field>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}

function DeleteProject({ project, onClose }: { project: PlatformProject; onClose: () => void }) {
  const remove = useProjectChange(
    () => deleteProject({ path: { project: project.name } }),
    () => {
      toast.add({ title: `Deleted ${bothNames(project)}.` });
      onClose();
    },
  );
  return (
    <DeleteDialog
      submit="Delete project"
      name={project.name}
      title={`Delete ${bothNames(project)}?`}
      isPending={remove.isPending}
      error={remove.error}
      onDelete={remove.mutate}
      onClose={onClose}
    >
      Nothing brings it back. The name can be used again.
    </DeleteDialog>
  );
}
