import { EmptyState } from "#/components/ui/EmptyState";

export function ConnectionNotFound() {
  return (
    <div className="px-8 pt-10">
      <EmptyState title="Connection not found">It may have been deleted, or have another name now.</EmptyState>
    </div>
  );
}
