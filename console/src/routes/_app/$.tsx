import { createFileRoute } from "@tanstack/react-router";
import { EmptyState } from "#/components/ui/EmptyState";

// A route, not the router's notFoundComponent, which would answer a visitor who is not signed in.
export const Route = createFileRoute("/_app/$")({
  component: NotFound,
});

function NotFound() {
  return (
    <div className="px-8 pt-10">
      <EmptyState title="Page not found">There is no page at this address.</EmptyState>
    </div>
  );
}
