import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import {
  changeServiceAccount,
  createServiceAccountSecret,
  deleteServiceAccount,
  type NewSecret,
  revokeServiceAccountSecret,
  type ServiceAccount,
  type ServiceAccountSecret,
} from "#/api";
import { AccessPage } from "#/components/AccessPage";
import { CreateServiceAccount } from "#/components/CreateServiceAccount";
import { DeleteDialog } from "#/components/DeleteDialog";
import { ErrorMessage } from "#/components/ErrorMessage";
import { Icon } from "#/components/Icon";
import { SecretDialog } from "#/components/SecretDialog";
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
import { EmptyState } from "#/components/ui/EmptyState";
import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from "#/components/ui/Menu";
import { grantsQuery, serviceAccountsQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

const MAX_SECRETS = 2;

export const Route = createFileRoute("/_app/p/$project/access/service-accounts")({
  loader: ({ context: { queryClient }, params: { project } }) =>
    Promise.all([queryClient.fetchQuery(serviceAccountsQuery(project)), queryClient.fetchQuery(grantsQuery(project))]),
  component: ServiceAccounts,
});

function ServiceAccounts() {
  const project = useProject();
  const { data: accounts } = useSuspenseQuery(serviceAccountsQuery(project.name));
  const { data: grants } = useSuspenseQuery(grantsQuery(project.name));
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<NewSecret>();
  const [revoking, setRevoking] = useState<{ account: ServiceAccount; secret: ServiceAccountSecret }>();
  const [deleting, setDeleting] = useState<ServiceAccount>();
  const enable = useProjectChange(
    ({ id, enabled }: Pick<ServiceAccount, "id" | "enabled">) =>
      changeServiceAccount({ path: { project: project.name, account: id }, body: { enabled } }),
    ({ data }) => toast.add({ title: `${data.enabled ? "Enabled" : "Disabled"} ${data.name}.` }),
  );
  const createSecret = useProjectChange(
    (account: string) => createServiceAccountSecret({ path: { project: project.name, account } }),
    ({ data }) => setCreated(data),
  );
  const isPending = enable.isPending || createSecret.isPending;
  const failed = [enable, createSecret].find((change) => change.error);
  const create = (
    <Button type="button" onClick={() => setCreating(true)}>
      <Icon name="plus" />
      Create service account
    </Button>
  );
  return (
    <AccessPage
      action={create}
      banner={
        failed?.error && (
          <Banner tone="fail" role="alert" className="mb-0" onDismiss={failed.reset}>
            {failed.error.message}
          </Banner>
        )
      }
      noun={["service account", "service accounts"]}
      rows={accounts}
      rowKey={(account) => account.id}
      filterText={({ name, id }) => [name, id].join("\n")}
      columns={[
        {
          header: "Name",
          sortValue: (account) => account.name,
          cell: (account) => (
            <>
              <div>{account.name}</div>
              <div className="font-normal text-muted text-sm">client id {account.id}</div>
            </>
          ),
        },
        {
          header: "State",
          sortValue: (account) => (account.enabled ? "enabled" : "disabled"),
          cell: ({ enabled }) => <Badge tone={enabled ? "ok" : "neutral"}>{enabled ? "enabled" : "disabled"}</Badge>,
        },
        {
          header: "Secrets",
          cell: ({ secrets }) =>
            secrets.length === 0 ? (
              <span className="text-muted">none</span>
            ) : (
              <ul className="m-0 flex list-none flex-col gap-0.5 p-0 text-sm">
                {secrets.map((secret) => (
                  <li key={secret.id}>
                    …{secret.ending}{" "}
                    <span className="text-muted">
                      created {when(secret.createdAt)},{" "}
                      {secret.lastUsedAt ? `last used ${when(secret.lastUsedAt)}` : "never used"}
                    </span>
                  </li>
                ))}
              </ul>
            ),
        },
        {
          header: "Grants",
          cell: (account) => grants.filter(({ principal }) => principal.id === account.id).length,
        },
      ]}
      rowActions={(account) => {
        const isFull = account.secrets.length >= MAX_SECRETS;
        return (
          <Menu>
            <MenuTrigger
              render={
                <Button
                  type="button"
                  variant="quiet"
                  size="sm"
                  iconOnly
                  disabled={isPending}
                  aria-label={`Actions for ${account.name}`}
                />
              }
            >
              <Icon name="more" />
            </MenuTrigger>
            <MenuContent align="end">
              <MenuItem
                disabled={isFull}
                className="data-[disabled]:cursor-not-allowed data-[disabled]:text-muted"
                onClick={() => createSecret.mutate(account.id)}
              >
                <Icon name="plus" />
                {isFull ? "Two secrets: revoke one first" : "Create secret"}
              </MenuItem>
              {account.secrets.map((secret) => (
                <MenuItem key={secret.id} onClick={() => setRevoking({ account, secret })}>
                  <Icon name="close" />
                  Revoke secret …{secret.ending}
                </MenuItem>
              ))}
              <MenuSeparator />
              <MenuItem onClick={() => enable.mutate({ id: account.id, enabled: !account.enabled })}>
                <Icon name={account.enabled ? "stop" : "play"} />
                {account.enabled ? "Disable" : "Enable"}
              </MenuItem>
              <MenuItem className="text-danger data-[highlighted]:text-danger" onClick={() => setDeleting(account)}>
                <Icon name="delete" />
                Delete
              </MenuItem>
            </MenuContent>
          </Menu>
        );
      }}
      empty={
        <EmptyState title="No service accounts" action={create}>
          Runs act as a service account, and clients outside, such as dbt on your own computer, sign in with one.
        </EmptyState>
      }
      below={
        <p className="m-0 text-muted text-sm">
          A service account reaches only what grants give it. Disabled or deleted, it is refused at its next request. A
          revoked secret gets no new token; those it got work until they expire, within an hour.
        </p>
      }
    >
      {creating && <CreateServiceAccount onClose={() => setCreating(false)} />}
      {created && <SecretDialog created={created} onClose={() => setCreated(undefined)} />}
      {revoking && <RevokeSecret {...revoking} onClose={() => setRevoking(undefined)} />}
      {deleting && <DeleteServiceAccount account={deleting} onClose={() => setDeleting(undefined)} />}
    </AccessPage>
  );
}

function RevokeSecret({
  account,
  secret,
  onClose,
}: {
  account: ServiceAccount;
  secret: ServiceAccountSecret;
  onClose: () => void;
}) {
  const project = useProject();
  const revoke = useProjectChange(
    () => revokeServiceAccountSecret({ path: { project: project.name, account: account.id, secret: secret.id } }),
    () => {
      toast.add({ title: `Revoked secret …${secret.ending} of ${account.name}.` });
      onClose();
    },
  );
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogTitle>
          Revoke secret …{secret.ending} of {account.name}?
        </AlertDialogTitle>
        <AlertDialogDescription>
          Whoever signs in with it gets no new token. Tokens it got work until they expire, within an hour. To stop
          those too, disable the account.
        </AlertDialogDescription>
        <ErrorMessage error={revoke.error} />
        <AlertDialogActions>
          <AlertDialogClose render={<Button type="button" variant="quiet" />}>Cancel</AlertDialogClose>
          <Button type="button" variant="danger" disabled={revoke.isPending} onClick={() => revoke.mutate()}>
            Revoke
          </Button>
        </AlertDialogActions>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function DeleteServiceAccount({ account, onClose }: { account: ServiceAccount; onClose: () => void }) {
  const project = useProject();
  const remove = useProjectChange(
    () => deleteServiceAccount({ path: { project: project.name, account: account.id } }),
    () => {
      toast.add({ title: `Deleted ${account.name}.` });
      onClose();
    },
  );
  return (
    <DeleteDialog
      submit="Delete service account"
      name={account.name}
      title={`Delete ${account.name}?`}
      isPending={remove.isPending}
      error={remove.error}
      onDelete={() => remove.mutate()}
      onClose={onClose}
    >
      Its secrets and grants go with it. Whoever signs in with it is refused from their next request on.
    </DeleteDialog>
  );
}
