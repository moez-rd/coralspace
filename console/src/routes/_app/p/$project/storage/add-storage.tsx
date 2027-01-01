import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { FormPage, FormSection } from "#/components/FormPage";
import { useStorageForm } from "#/components/StorageForm";
import { Banner } from "#/components/ui/Banner";
import { useProject } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/storage/add-storage")({
  component: AddStoragePage,
});

function AddStoragePage() {
  const project = useProject();
  const navigate = useNavigate();
  const params = { project: project.name };
  const form = useStorageForm(() => void navigate({ to: "/p/$project/storage", params }));
  if (project.role !== "owner") {
    return (
      <div className="px-8 pt-10">
        <Banner tone="info">Only owners add storage.</Banner>
      </div>
    );
  }
  return (
    <FormPage
      breadcrumb={[
        { label: project.displayName, to: "/p/$project", params },
        { label: "Storage", to: "/p/$project/storage", params },
        { label: "Add storage" },
      ]}
      title="Add storage"
      summary={`An S3-compatible storage of your own, with STS. Only ${project.displayName} can use it.`}
      submit="Add storage"
      pending="Testing, then saving…"
      isPending={form.isPending}
      error={form.error}
      cancel={{ to: "/p/$project/storage", params }}
      note="Added only if AssumeRole works with this key."
      onSubmit={form.submit}
    >
      <FormSection title="Storage">{form.place}</FormSection>
      <FormSection title="Key">{form.key}</FormSection>
    </FormPage>
  );
}
