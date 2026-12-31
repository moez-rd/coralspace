import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { createCatalog } from "#/api";
import { FormPage, FormSection } from "#/components/FormPage";
import { Banner } from "#/components/ui/Banner";
import { Field } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { fieldError, formError } from "#/lib/api.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

// No catalog can have this address: a name takes no hyphen.
export const Route = createFileRoute("/_app/p/$project/catalogs/new-catalog")({
  component: NewCatalog,
});

function NewCatalog() {
  const project = useProject();
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const create = useProjectChange(
    () => createCatalog({ path: { project: project.name }, body: { name } }),
    ({ data }) => {
      toast.add({ title: `Created ${data.name}.` });
      void navigate({
        to: "/p/$project/catalogs/$catalog",
        params: { project: project.name, catalog: data.name },
      });
    },
  );
  if (project.role !== "owner") {
    return (
      <div className="px-8 pt-10">
        <Banner tone="info">Only owners create catalogs.</Banner>
      </div>
    );
  }
  return (
    <FormPage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params: { project: project.name } },
        { label: "Catalogs", to: "/p/$project/catalogs", params: { project: project.name } },
        { label: "Create catalog" },
      ]}
      title="Create catalog"
      submit="Create catalog"
      pending="Creating…"
      isPending={create.isPending}
      error={formError(create.error, ["name"])}
      cancel={{ to: "/p/$project/catalogs", params: { project: project.name } }}
      onSubmit={create.mutate}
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
    </FormPage>
  );
}
