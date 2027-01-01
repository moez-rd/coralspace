import { useQuery } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { createCatalog } from "#/api";
import { AddStorage } from "#/components/AddStorage";
import { ErrorMessage } from "#/components/ErrorMessage";
import { FormPage, FormSection } from "#/components/FormPage";
import { Icon } from "#/components/Icon";
import { Banner } from "#/components/ui/Banner";
import { Button } from "#/components/ui/Button";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "#/components/ui/Collapsible";
import { Field } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { RadioCards } from "#/components/ui/RadioCards";
import { fieldError, formError, storagesQuery } from "#/lib/api.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

// No catalog can have this address: a name takes no hyphen.
export const Route = createFileRoute("/_app/p/$project/catalogs/new-catalog")({
  component: NewCatalog,
});

function NewCatalog() {
  if (useProject().role !== "owner") {
    return (
      <div className="px-8 pt-10">
        <Banner tone="info">Only owners create catalogs.</Banner>
      </div>
    );
  }
  return <NewCatalogForm />;
}

function NewCatalogForm() {
  const project = useProject();
  const navigate = useNavigate();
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
      void navigate({
        to: "/p/$project/catalogs/$catalog",
        params: { project: project.name, catalog: data.name },
      });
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

  return (
    <>
      <FormPage
        breadcrumb={[
          { label: project.displayName, to: "/p/$project", params: { project: project.name } },
          { label: "Catalogs", to: "/p/$project/catalogs", params: { project: project.name } },
          { label: "Create catalog" },
        ]}
        title="Create catalog"
        submit="Create catalog"
        pending="Creating…"
        isPending={create.isPending || (isExternal && !storage)}
        error={formError(create.error, ["name", "bucket"])}
        cancel={{ to: "/p/$project/catalogs", params: { project: project.name } }}
        onSubmit={submit}
      >
        <FormSection title="Name">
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
        </FormSection>
        <Collapsible>
          <CollapsibleTrigger className="group text-muted text-sm hover:text-text">
            <Icon name="chevron-right" className="group-data-[panel-open]:rotate-90" />
            Advanced
          </CollapsibleTrigger>
          <CollapsiblePanel>
            <div className="mt-3">
              <FormSection title="Storage">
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
                  <Field
                    label="Bucket"
                    hint={refusal.reason}
                    error={bucketError === refusal.reason ? null : bucketError}
                  >
                    <Input
                      required
                      autoComplete="off"
                      maxLength={63}
                      value={bucket}
                      onChange={(event) => setBucket(event.target.value)}
                    />
                  </Field>
                )}
              </FormSection>
            </div>
          </CollapsiblePanel>
        </Collapsible>
      </FormPage>
      {adding && (
        <AddStorage
          onAdded={(added) => {
            setPicked(added.name);
            create.reset();
          }}
          onClose={() => setAdding(false)}
        />
      )}
    </>
  );
}
