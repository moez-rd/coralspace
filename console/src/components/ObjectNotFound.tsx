import { EmptyState } from "#/components/ui/EmptyState";

export function ObjectNotFound({ kind }: { kind: "Catalog" | "Namespace" | "Table" }) {
  return (
    <div className="px-8 pt-10">
      <EmptyState title={`${kind} not found`}>
        It may have been deleted, or you may not have access to it: both look the same.
      </EmptyState>
    </div>
  );
}
