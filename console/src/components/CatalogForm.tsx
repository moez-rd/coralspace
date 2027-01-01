import { useQuery } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { type Catalog, createCatalog } from "#/api";
import { AddStorage } from "#/components/AddStorage";
import { DialogForm } from "#/components/DialogForm";
import { ErrorMessage } from "#/components/ErrorMessage";
import { Icon } from "#/components/Icon";
import { Button } from "#/components/ui/Button";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "#/components/ui/Collapsible";
import { Dialog, DialogContent } from "#/components/ui/Dialog";
import { Field } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { RadioCards } from "#/components/ui/RadioCards";
import { fieldError, formError, storagesQuery } from "#/lib/api.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

/** The fields of a new catalog, for its page and for the dialog that another form opens. */
export function useCatalogForm(onCreated: (catalog: Catalog) => void) {
  const project = useProject();
  const storages = useQuery(storagesQuery(project.name));
  const [name, setName] = useState("");
  const [isExternal, setIsExternal] = useState(false);
  const [picked, setPicked] = useState<string>();
  const [bucket, setBucket] = useState("");
  /** The storage that makes no bucket for its key, and what it said. */
  const [refusal, setRefusal] = useState<{ storage: string; reason: string }>();
  const [adding, setAdding] = useState(false);

  const external = (storages.data ?? []).flatMap((one) =>
    one.name ? [{ name: one.name, endpoint: one.endpoint }] : [],
  );
  const storage = isExternal ? (picked ?? external[0]?.name) : undefined;
  const asksBucket = storage !== undefined && refusal?.storage === storage;
  const create = useProjectChange(
    () =>
      createCatalog({
        path: { project: project.name },
        body: { name, storage, bucket: asksBucket ? bucket : undefined },
      }),
    ({ data }) => {
      toast.add({ title: `Created ${data.name}.` });
      onCreated(data);
    },
  );
  const bucketError = fieldError(create.error, "bucket");

  function submit() {
    create.mutate(undefined, {
      onError: (error) => {
        const reason = fieldError(error, "bucket");
        if (storage && reason && !asksBucket) setRefusal({ storage, reason });
      },
    });
  }

  return {
    submit,
    isPending: create.isPending || (isExternal && !storage),
    error: formError(create.error, ["name", "bucket"]),
    name: (
      <Field label="Name" hint={`${name || "name"}.raw.orders`} error={fieldError(create.error, "name")}>
        <Input
          required
          autoComplete="off"
          pattern="[a-z][a-z0-9_]*"
          title="Use lowercase letters, digits and _, starting with a letter."
          maxLength={40}
          value={name}
          onChange={(event) => setName(event.target.value)}
        />
      </Field>
    ),
    storage: (
      <>
        <RadioCards
          label="Storage"
          columns={2}
          value={isExternal ? "external" : "built_in"}
          onValueChange={(where) => {
            setIsExternal(where === "external");
            create.reset();
          }}
          options={[
            { value: "built_in", title: "Built-in", hint: "The platform’s own." },
            { value: "external", title: "External", hint: "Your own S3 storage." },
          ]}
        />
        {isExternal && (
          <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between gap-3">
              <span className="font-medium">External storage</span>
              <Button type="button" variant="quiet" onClick={() => setAdding(true)}>
                <Icon name="plus" />
                Add storage
              </Button>
            </div>
            <ErrorMessage error={storages.error} />
            {storage && (
              <RadioCards
                label="External storage"
                columns={2}
                value={storage}
                onValueChange={(next) => {
                  setPicked(next);
                  create.reset();
                }}
                options={external.map((one) => ({ value: one.name, title: one.name, hint: one.endpoint }))}
              />
            )}
            {storages.data && !storage && (
              <p className="m-0 text-muted text-sm">No external storage yet. Add one to use it.</p>
            )}
          </div>
        )}
        {asksBucket && (
          <Field label="Bucket" hint={refusal.reason} error={bucketError === refusal.reason ? null : bucketError}>
            <Input
              required
              autoComplete="off"
              maxLength={63}
              value={bucket}
              onChange={(event) => setBucket(event.target.value)}
            />
          </Field>
        )}
      </>
    ),
    dialog: adding && (
      <AddStorage
        onAdded={(added) => {
          setPicked(added.name);
          create.reset();
        }}
        onClose={() => setAdding(false)}
      />
    ),
  };
}

export function CreateCatalog({ onCreated, onClose }: { onCreated: (catalog: Catalog) => void; onClose: () => void }) {
  const form = useCatalogForm((catalog) => {
    onCreated(catalog);
    onClose();
  });
  return (
    <Dialog open onOpenChange={(open) => !open && !form.isPending && onClose()}>
      <DialogContent title="Create catalog">
        <DialogForm
          submit="Create catalog"
          pending="Creating…"
          isPending={form.isPending}
          error={form.error}
          onSubmit={form.submit}
        >
          {form.name}
          <Advanced>
            <div className="flex flex-col gap-4">{form.storage}</div>
          </Advanced>
        </DialogForm>
        {form.dialog}
      </DialogContent>
    </Dialog>
  );
}

export function Advanced({ children }: { children: ReactNode }) {
  return (
    <Collapsible>
      <CollapsibleTrigger className="group text-muted text-sm hover:text-text">
        <Icon name="chevron-right" className="group-data-[panel-open]:rotate-90" />
        Advanced
      </CollapsibleTrigger>
      <CollapsiblePanel>
        <div className="mt-3">{children}</div>
      </CollapsiblePanel>
    </Collapsible>
  );
}
