import { createFileRoute } from "@tanstack/react-router";
import { grantsQuery, membersQuery, namespacesQuery } from "#/lib/api.ts";
import { loadServiceAccounts } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog")({
  loader: ({ context: { queryClient }, params: { project, catalog } }) =>
    Promise.all([
      queryClient.fetchQuery(namespacesQuery(project, catalog)),
      queryClient.fetchQuery(grantsQuery(project)),
      queryClient.fetchQuery(membersQuery(project)),
      loadServiceAccounts(queryClient, project),
    ]),
});
