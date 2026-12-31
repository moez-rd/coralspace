import { QueryClient } from "@tanstack/react-query";
import { createRouter } from "@tanstack/react-router";
import { routeTree } from "#/routeTree.gen.ts";

export function createAppRouter() {
  // A second try rarely helps, and it would hold back the Sign in page.
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return createRouter({ routeTree, context: { queryClient } });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}
