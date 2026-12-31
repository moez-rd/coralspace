import { type ErrorComponentProps, useRouter } from "@tanstack/react-router";
import { ErrorMessage } from "#/components/ErrorMessage";
import { Button } from "#/components/ui/Button";
import { EmptyState } from "#/components/ui/EmptyState";
import { ApiError } from "#/lib/api.ts";

export function PageError({ error }: ErrorComponentProps) {
  const router = useRouter();
  if (error instanceof ApiError && (error.status === 403 || error.status === 404)) {
    return (
      <div className="px-8 pt-10">
        <EmptyState title={error.status === 403 ? "Not for your role" : "Not found"}>{error.message}</EmptyState>
      </div>
    );
  }
  return (
    <div className="px-8 pt-10">
      <h1>This page could not be shown</h1>
      <ErrorMessage error={error} />
      <Button type="button" onClick={() => void router.invalidate()}>
        Try again
      </Button>
    </div>
  );
}
