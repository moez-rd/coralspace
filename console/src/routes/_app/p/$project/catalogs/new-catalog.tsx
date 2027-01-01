import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Advanced, useCatalogForm } from "#/components/CatalogForm";
import { FormPage, FormSection } from "#/components/FormPage";
import { Banner } from "#/components/ui/Banner";
import { useProject } from "#/lib/project.ts";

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
  const form = useCatalogForm(({ name }) => {
    void navigate({ to: "/p/$project/catalogs/$catalog", params: { project: project.name, catalog: name } });
  });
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
        isPending={form.isPending}
        error={form.error}
        cancel={{ to: "/p/$project/catalogs", params: { project: project.name } }}
        onSubmit={form.submit}
      >
        <FormSection title="Name">{form.name}</FormSection>
        <Advanced>
          <FormSection title="Storage">{form.storage}</FormSection>
        </Advanced>
      </FormPage>
      {form.dialog}
    </>
  );
}
