import { QueryClient } from "@tanstack/react-query";
import { createRouter } from "@tanstack/react-router";
import { PageError } from "#/components/PageError";
import { routeTree } from "#/routeTree.gen.ts";

export function createAppRouter() {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: {
        // A second try rarely helps, and it would hold back the Sign in page.
        retry: false,
        // A page shows what its route has just read, without reading it again.
        staleTime: 5_000,
      },
    },
  });
  return createRouter({ routeTree, context: { queryClient }, defaultErrorComponent: PageError });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}
