import { createFileRoute } from "@tanstack/react-router";
import { catalogsQuery, grantsQuery, membersQuery, namespacesQuery } from "#/lib/api.ts";
import { loadServiceAccounts } from "#/lib/project.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog")({
  loader: async ({ context: { queryClient }, params: { project, catalog } }) => {
    const readNamespaces = async () => {
      const catalogs = await queryClient.fetchQuery(catalogsQuery(project));
      // Without the catalog, the page itself says that it is not found.
      if (catalogs.some(({ name }) => name === catalog)) {
        await queryClient.fetchQuery(namespacesQuery(project, catalog));
      }
    };
    await Promise.all([
      readNamespaces(),
      queryClient.fetchQuery(grantsQuery(project)),
      queryClient.fetchQuery(membersQuery(project)),
      loadServiceAccounts(queryClient, project),
    ]);
  },
});
