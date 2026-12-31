import { createFileRoute, type ErrorComponentProps, Outlet, redirect, useRouter } from "@tanstack/react-router";
import { ErrorMessage } from "#/components/ErrorMessage";
import { Sidebar } from "#/components/Sidebar.tsx";
import { Button } from "#/components/ui/Button";
import { ApiError, meQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app")({
  beforeLoad: async ({ context, location }) => {
    try {
      // Read again on the way to every page, so that an ended session or membership shows at the next click.
      await context.queryClient.fetchQuery(meQuery);
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        throw redirect({ to: "/sign-in", search: location.href === "/" ? {} : { next: location.href } });
      }
      throw error;
    }
  },
  component: App,
  errorComponent: AppError,
});

function App() {
  return (
    <div className="flex min-h-dvh">
      <Sidebar />
      <main className="min-w-0 flex-1">
        <Outlet />
      </main>
    </div>
  );
}

function AppError({ error }: ErrorComponentProps) {
  const router = useRouter();
  return (
    <main className="grid min-h-dvh place-items-center px-8">
      <div>
        <h1>Coralspace does not answer as it should</h1>
        <ErrorMessage error={error} />
        <Button type="button" onClick={() => void router.invalidate()}>
          Try again
        </Button>
      </div>
    </main>
  );
}
