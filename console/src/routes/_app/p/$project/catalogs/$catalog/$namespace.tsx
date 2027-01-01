import { createFileRoute } from "@tanstack/react-router";
import { tablesQuery, targetsQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace")({
  loader: ({ context: { queryClient }, params: { project, catalog, namespace } }) =>
    Promise.all([
      queryClient.fetchQuery(tablesQuery(project, catalog, namespace)),
      queryClient.fetchQuery(targetsQuery(project, "ingestion")),
      queryClient.fetchQuery(targetsQuery(project, "transformation")),
    ]),
});
