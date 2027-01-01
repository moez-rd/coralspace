import { useSuspenseQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { type ReactNode, useState } from "react";
import { deleteStorage, replaceStorageKey } from "#/api";
import { DeleteDialog } from "#/components/DeleteDialog";
import { DialogForm } from "#/components/DialogForm";
import { Icon } from "#/components/Icon";
import { ListPage } from "#/components/ListPage";
import { KeyFields } from "#/components/StorageForm";
import { Button } from "#/components/ui/Button";
import { Dialog, DialogContent } from "#/components/ui/Dialog";
import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from "#/components/ui/Menu";
import { storagesQuery } from "#/lib/api.ts";
import { when } from "#/lib/format.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { shortKey, storageName } from "#/lib/storage.ts";
import { buttonStyles } from "#/lib/styles";
import { toast } from "#/lib/toast";

export const Route = createFileRoute("/_app/p/$project/storage/")({
  loader: ({ context, params }) => context.queryClient.fetchQuery(storagesQuery(params.project)),
  component: StorageList,
});

function StorageList() {
  const project = useProject();
  const { data: storages } = useSuspenseQuery(storagesQuery(project.name));
  const [replacing, setReplacing] = useState<string>();
  const [deleting, setDeleting] = useState<string>();
  return (
    <ListPage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params: { project: project.name } },
        { label: "Storage" },
      ]}
      title="Storage"
      action={
        <Link
          to="/p/$project/storage/add-storage"
          params={{ project: project.name }}
          className={buttonStyles("primary")}
        >
          <Icon name="plus" />
          Add storage
        </Link>
      }
      noun={["storage", "storages"]}
      rows={storages}
      rowKey={storageName}
      filterText={(storage) => [storageName(storage), storage.endpoint, ...storage.catalogs].join("\n")}
      columns={[
        {
          header: "Name",
          sortValue: storageName,
          cell: (storage) => (
            <>
              {storageName(storage)}
              <Under>
                {storage.kind === "built_in" ? "Open to every project" : `Added ${when(storage.createdAt)}`}
              </Under>
            </>
          ),
        },
        {
          header: "Endpoint",
          sortValue: (storage) => storage.endpoint,
          cell: ({ endpoint, publishedEndpoint }) => (
            <>
              {endpoint}
              {publishedEndpoint && <Under>From outside: {publishedEndpoint}</Under>}
            </>
          ),
        },
        {
          header: "Region",
          sortValue: (storage) => storage.region,
          cell: ({ region, pathStyle }) => (
            <>
              {region}
              <Under>{pathStyle ? "Path-style" : "Virtual-host"}</Under>
            </>
          ),
        },
        {
          header: "Access key",
          cell: ({ accessKeyId, keyReplacedAt, roleArn }) =>
            accessKeyId ? (
              <>
                <span title={accessKeyId}>{shortKey(accessKeyId)}</span>
                {keyReplacedAt && <Under>Replaced {when(keyReplacedAt)}</Under>}
                {roleArn && <Under>{roleArn}</Under>}
              </>
            ) : (
              <span className="text-muted">—</span>
            ),
        },
        {
          header: "Catalogs",
          cell: ({ catalogs }) =>
            catalogs.length === 0 ? (
              <span className="text-muted">none</span>
            ) : (
              <span className="flex flex-wrap gap-x-2">
                {catalogs.map((catalog) => (
                  <Link key={catalog} to="/p/$project/catalogs/$catalog" params={{ project: project.name, catalog }}>
                    {catalog}
                  </Link>
                ))}
              </span>
            ),
        },
      ]}
      rowActions={({ name }) =>
        name && (
          <Menu>
            <MenuTrigger
              render={<Button type="button" variant="quiet" size="sm" iconOnly aria-label={`Actions for ${name}`} />}
            >
              <Icon name="more" />
            </MenuTrigger>
            <MenuContent align="end">
              <MenuItem onClick={() => setReplacing(name)}>
                <Icon name="refresh" />
                Replace key
              </MenuItem>
              <MenuSeparator />
              <MenuItem className="text-danger data-[highlighted]:text-danger" onClick={() => setDeleting(name)}>
                <Icon name="delete" />
                Delete storage
              </MenuItem>
            </MenuContent>
          </Menu>
        )
      }
      empty={null}
    >
      {replacing && <ReplaceKey storage={replacing} onClose={() => setReplacing(undefined)} />}
      {deleting && <DeleteStorage storage={deleting} onClose={() => setDeleting(undefined)} />}
    </ListPage>
  );
}

function Under({ children }: { children: ReactNode }) {
  return <div className="font-normal text-muted text-sm">{children}</div>;
}

function ReplaceKey({ storage, onClose }: { storage: string; onClose: () => void }) {
  const project = useProject();
  const [key, setKey] = useState({ accessKeyId: "", secretAccessKey: "" });
  const replace = useProjectChange(
    () => replaceStorageKey({ path: { project: project.name, storage }, body: key }),
    () => {
      toast.add({ title: `Replaced the key of ${storage}.` });
      onClose();
    },
  );
  return (
    <Dialog open onOpenChange={(open) => !open && !replace.isPending && onClose()}>
      <DialogContent
        title={`Replace the key of ${storage}`}
        description="The new key replaces the old one only if AssumeRole works with it."
      >
        <DialogForm
          submit="Replace key"
          pending="Testing…"
          isPending={replace.isPending}
          error={replace.error}
          onSubmit={replace.mutate}
        >
          <KeyFields {...key} onChange={(change) => setKey({ ...key, ...change })} />
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}

function DeleteStorage({ storage, onClose }: { storage: string; onClose: () => void }) {
  const project = useProject();
  const remove = useProjectChange(
    () => deleteStorage({ path: { project: project.name, storage } }),
    () => {
      toast.add({ title: `Deleted ${storage}.` });
      onClose();
    },
  );
  return (
    <DeleteDialog
      submit="Delete storage"
      name={storage}
      title={`Delete ${storage}?`}
      isPending={remove.isPending}
      error={remove.error}
      onDelete={() => remove.mutate()}
      onClose={onClose}
    >
      Its saved key goes with it. The buckets and files in it stay.
    </DeleteDialog>
  );
}
