import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { type ReactNode, useState } from "react";
import { addMember, changeMember, type Member, removeMember } from "#/api";
import { Avatar } from "#/components/Avatar";
import { DialogForm } from "#/components/DialogForm";
import { ErrorMessage } from "#/components/ErrorMessage";
import { Icon } from "#/components/Icon";
import { ListPage } from "#/components/ListPage";
import {
  AlertDialog,
  AlertDialogActions,
  AlertDialogClose,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from "#/components/ui/AlertDialog";
import { Badge } from "#/components/ui/Badge";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { Dialog, DialogContent } from "#/components/ui/Dialog";
import { EmptyState } from "#/components/ui/EmptyState";
import { Field, Fieldset } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from "#/components/ui/Menu";
import { RadioGroup, RadioItem } from "#/components/ui/RadioGroup";
import { fieldError, formError, membersQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { useMe, useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/p/$project/access/members")({
  loader: ({ context, params }) => context.queryClient.fetchQuery(membersQuery(params.project)),
  component: Members,
});

type Role = Member["role"];

const WITH_ARTICLE: Record<Role, string> = { owner: "an owner", member: "a member" };

function Members() {
  const project = useProject();
  const { data: members } = useSuspenseQuery(membersQuery(project.name));
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Member>();
  const changeRole = useProjectChange(
    ({ id, role }: { id: string; role: Role }) =>
      changeMember({ path: { project: project.name, user: id }, body: { role } }),
    ({ data }) => toast.add({ title: `${data.name} is now ${WITH_ARTICLE[data.role]}.` }),
  );
  const isOwner = project.role === "owner";
  return (
    <ListPage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params: { project: project.name } },
        { label: "Access" },
      ]}
      title="Access"
      tabs={[{ label: "Members", to: "/p/$project/access/members", params: { project: project.name } }]}
      action={
        isOwner && (
          <Button type="button" onClick={() => setAdding(true)}>
            <Icon name="plus" />
            Add member
          </Button>
        )
      }
      banner={
        changeRole.error && (
          <Banner tone="fail" role="alert" className="mb-0" onDismiss={changeRole.reset}>
            {changeRole.error.message}
          </Banner>
        )
      }
      noun={["member", "members"]}
      rows={members}
      rowKey={(member) => member.id}
      filterText={({ name, email, role }) => [name, email, role].join("\n")}
      columns={[
        {
          header: "User",
          sortValue: (member) => member.name,
          cell: (member) => (
            <div className="flex items-center gap-2.5">
              <Avatar name={member.name} />
              <div>
                <div>{member.name}</div>
                <div className="font-normal text-muted text-sm">{member.email}</div>
              </div>
            </div>
          ),
        },
        {
          header: "Role",
          sortValue: (member) => member.role,
          cell: (member) => <Badge tone={member.role === "owner" ? "info" : "neutral"}>{member.role}</Badge>,
        },
        {
          header: "Added",
          sortValue: (member) => Date.parse(member.addedAt),
          cell: (member) => <time dateTime={member.addedAt}>{when(member.addedAt)}</time>,
        },
      ]}
      rowActions={
        isOwner
          ? (member) => {
              const other: Role = member.role === "owner" ? "member" : "owner";
              return (
                <Menu>
                  <MenuTrigger
                    render={
                      <Button
                        type="button"
                        variant="quiet"
                        size="sm"
                        iconOnly
                        disabled={changeRole.isPending}
                        aria-label={`Actions for ${member.name}`}
                      />
                    }
                  >
                    <Icon name="more" />
                  </MenuTrigger>
                  <MenuContent align="end">
                    <MenuItem onClick={() => changeRole.mutate({ id: member.id, role: other })}>
                      <Icon name="person" />
                      Make {other}
                    </MenuItem>
                    <MenuSeparator />
                    <MenuItem
                      className="text-danger data-[highlighted]:text-danger"
                      onClick={() => setRemoving(member)}
                    >
                      <Icon name="delete" />
                      Remove from project
                    </MenuItem>
                  </MenuContent>
                </Menu>
              );
            }
          : undefined
      }
      empty={<EmptyState title="No members" />}
      below={
        <p className="m-0 text-muted text-sm">
          Owners see all data and can change anything in the project, including its members. Members see only the data
          they are given access to.
        </p>
      }
    >
      {adding && <AddMember onClose={() => setAdding(false)} />}
      {removing && <RemoveMember member={removing} onClose={() => setRemoving(undefined)} />}
    </ListPage>
  );
}

function AddMember({ onClose }: { onClose: () => void }) {
  const project = useProject();
  const [email, setEmail] = useState("");
  const [role, setRole] = useState<Role>("member");
  const add = useProjectChange(
    () => addMember({ path: { project: project.name }, body: { email, role } }),
    ({ data }) => {
      toast.add({ title: `${data.name} is now ${WITH_ARTICLE[data.role]}.` });
      onClose();
    },
  );
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent title="Add member">
        <DialogForm
          submit="Add member"
          pending="Adding…"
          isPending={add.isPending}
          error={formError(add.error, ["email"])}
          onSubmit={add.mutate}
        >
          <Field label="Email" hint="The user must have signed in once." error={fieldError(add.error, "email")}>
            <Input
              required
              type="email"
              autoComplete="off"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
            />
          </Field>
          <Fieldset legend="Role" className="gap-2">
            <RadioGroup value={role} onValueChange={setRole}>
              <RoleItem value="member" name="Member">
                Sees only the data they are given access to.
              </RoleItem>
              <RoleItem value="owner" name="Owner">
                Sees all data. Can change anything in the project, including its members.
              </RoleItem>
            </RadioGroup>
          </Fieldset>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}

function RoleItem({ value, name, children }: { value: Role; name: string; children: ReactNode }) {
  return (
    <RadioItem value={value} className="items-start [&>[role=radio]]:mt-[3px]">
      <span className="block">{name}</span>
      <span className="block font-normal text-muted text-sm">{children}</span>
    </RadioItem>
  );
}

function RemoveMember({ member, onClose }: { member: Member; onClose: () => void }) {
  const project = useProject();
  const isSelf = useMe().id === member.id;
  const navigate = useNavigate();
  const remove = useProjectChange(
    () => removeMember({ path: { project: project.name, user: member.id } }),
    () => {
      toast.add({ title: isSelf ? `You left ${project.displayName}.` : `Removed ${member.name}.` });
      if (isSelf) void navigate({ to: "/" });
      else onClose();
    },
  );
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogTitle>{isSelf ? `Leave ${project.displayName}?` : `Remove ${member.name}?`}</AlertDialogTitle>
        <AlertDialogDescription>
          {isSelf ? "You" : member.name} will no longer see {project.displayName}, unless an owner adds{" "}
          {isSelf ? "you" : "them"} again.
        </AlertDialogDescription>
        <ErrorMessage error={remove.error} />
        <AlertDialogActions>
          <AlertDialogClose render={<Button type="button" variant="quiet" />}>Cancel</AlertDialogClose>
          <Button type="button" variant="danger" disabled={remove.isPending} onClick={() => remove.mutate()}>
            {isSelf ? "Leave" : "Remove"}
          </Button>
        </AlertDialogActions>
      </AlertDialogContent>
    </AlertDialog>
  );
}
