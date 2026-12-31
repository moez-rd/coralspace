import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import { type Grant, takeGrant } from "#/api";
import { AccessPage } from "#/components/AccessPage";
import { ErrorMessage } from "#/components/ErrorMessage";
import { GiveGrant, Waiting } from "#/components/GiveGrant";
import { Icon } from "#/components/Icon";
import { LevelBadge } from "#/components/LevelBadge";
import { PrincipalIcon } from "#/components/PrincipalIcon";
import {
  AlertDialog,
  AlertDialogActions,
  AlertDialogClose,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from "#/components/ui/AlertDialog";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { catalogsQuery, grantsQuery, membersQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { loadServiceAccounts, useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/p/$project/access/grants")({
  loader: ({ context: { queryClient }, params: { project } }) =>
    Promise.all([
      queryClient.fetchQuery(grantsQuery(project)),
      queryClient.fetchQuery(membersQuery(project)),
      queryClient.fetchQuery(catalogsQuery(project)),
      loadServiceAccounts(queryClient, project),
    ]),
  component: Grants,
});

function Grants() {
  const project = useProject();
  const { data: grants } = useSuspenseQuery(grantsQuery(project.name));
  const [giving, setGiving] = useState(false);
  const [taking, setTaking] = useState<Grant>();
  const isOwner = project.role === "owner";
  return (
    <AccessPage
      action={
        isOwner && (
          <Button type="button" onClick={() => setGiving(true)}>
            <Icon name="plus" />
            Give grant
          </Button>
        )
      }
      banner={
        !isOwner && (
          <Banner tone="info" className="mb-0">
            You see the grants on what you may read. Owners reach everything and need no grant.
          </Banner>
        )
      }
      noun={["grant", "grants"]}
      rows={grants}
      rowKey={(grant) => grant.id}
      filterText={({ principal, level, object }) =>
        [principal.name, principal.email ?? "service account", level, object].join("\n")
      }
      columns={[
        {
          header: "To",
          sortValue: (grant) => grant.principal.name,
          cell: ({ principal }) => (
            <div className="flex items-center gap-2">
              <PrincipalIcon {...principal} />
              <div>
                <div>{principal.name}</div>
                <div className="font-normal text-muted text-sm">{principal.email ?? "service account"}</div>
              </div>
            </div>
          ),
        },
        {
          header: "Level",
          sortValue: (grant) => grant.level,
          cell: (grant) => <LevelBadge level={grant.level} />,
        },
        {
          header: "On",
          sortValue: (grant) => grant.object,
          cell: (grant) => (
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-muted">{grant.objectKind}</span>
              <span className="[overflow-wrap:anywhere]">{grant.object}</span>
              {grant.waiting && <Waiting />}
            </div>
          ),
        },
        {
          header: "Given",
          sortValue: (grant) => Date.parse(grant.givenAt),
          cell: (grant) => (
            <>
              {grant.givenBy}, <time dateTime={grant.givenAt}>{when(grant.givenAt)}</time>
            </>
          ),
        },
      ]}
      rowActions={
        isOwner
          ? (grant) => (
              <Button
                type="button"
                variant="quiet"
                size="sm"
                iconOnly
                aria-label={`Take ${grant.level} on ${grant.object} from ${grant.principal.name}`}
                onClick={() => setTaking(grant)}
              >
                <Icon name="delete" />
              </Button>
            )
          : undefined
      }
      empty={<EmptyState title="No grants">Members reach only what a grant gives them.</EmptyState>}
      below={
        <p className="m-0 text-muted text-sm">
          A grant on a catalog or namespace covers all it holds, also what is made later. Write includes read. A grant
          on a name that nothing has yet waits for it.
        </p>
      }
    >
      {giving && <GiveGrant onClose={() => setGiving(false)} />}
      {taking && <TakeGrant grant={taking} onClose={() => setTaking(undefined)} />}
    </AccessPage>
  );
}

function TakeGrant({ grant, onClose }: { grant: Grant; onClose: () => void }) {
  const project = useProject();
  const { principal, level, object } = grant;
  const take = useProjectChange(
    () => takeGrant({ path: { project: project.name, grant: grant.id } }),
    () => {
      toast.add({ title: `Took ${level} on ${object} from ${principal.name}.` });
      onClose();
    },
  );
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogTitle>Take the grant away?</AlertDialogTitle>
        <AlertDialogDescription>
          {principal.name} loses {level} on {object}, unless another grant gives it.
        </AlertDialogDescription>
        <ErrorMessage error={take.error} />
        <AlertDialogActions>
          <AlertDialogClose render={<Button type="button" variant="quiet" />}>Cancel</AlertDialogClose>
          <Button type="button" variant="danger" disabled={take.isPending} onClick={() => take.mutate()}>
            Take away
          </Button>
        </AlertDialogActions>
      </AlertDialogContent>
    </AlertDialog>
  );
}
