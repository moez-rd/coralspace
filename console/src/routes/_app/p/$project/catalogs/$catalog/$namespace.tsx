import { createFileRoute } from "@tanstack/react-router";
import { tablesQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace")({
  loader: ({ context, params: { project, catalog, namespace } }) =>
    context.queryClient.fetchQuery(tablesQuery(project, catalog, namespace)),
});
