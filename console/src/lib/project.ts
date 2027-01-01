import { type QueryClient, useMutation, useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { type LinkProps, useParams } from "@tanstack/react-router";
import {
  catalogsQuery,
  connectionsQuery,
  grantsQuery,
  meQuery,
  projectMemoryQuery,
  serviceAccountsQuery,
  toolsQuery,
} from "#/lib/api.ts";

/** The address of a project's page. */
export type ProjectPage = Extract<LinkProps["to"], `/p/$project${string}`>;

export function useMe() {
  return useSuspenseQuery(meQuery).data;
}

/** The project in the page's address, if the user is a member of it. */
export function useCurrentProject() {
  const { project } = useParams({ strict: false });
  return useMe().projects.find(({ name }) => name === project);
}

/** "Sales analytics (sales)": several projects may have the same display name. */
export function bothNames({ name, displayName }: { name: string; displayName: string }) {
  return name === displayName ? name : `${displayName} (${name})`;
}

/** For the pages of a project, which show only to its members. */
export function useProject() {
  const project = useCurrentProject();
  if (!project) throw new Error("This page is not in a project of the user");
  return project;
}

/** For the loader of a page that shows service accounts to owners and that members open too. */
export async function loadServiceAccounts(queryClient: QueryClient, project: string) {
  const { projects } = await queryClient.ensureQueryData(meQuery);
  if (projects.some(({ name, role }) => name === project && role === "owner")) {
    await queryClient.fetchQuery(serviceAccountsQuery(project));
  }
}

/** For the form of an ingestion or a transformation: what it picks from. */
export function loadTargetForm(queryClient: QueryClient, project: string) {
  return Promise.all([
    queryClient.fetchQuery(toolsQuery(project)),
    queryClient.fetchQuery(projectMemoryQuery(project)),
    queryClient.fetchQuery(connectionsQuery(project)),
    queryClient.fetchQuery(catalogsQuery(project)),
    queryClient.fetchQuery(grantsQuery(project)),
    loadServiceAccounts(queryClient, project),
  ]);
}

/** A change of projects or of what they hold. It may be the user's own project or role, so everything is read again. */
export function useProjectChange<Answer, Input = void>(
  change: (input: Input) => Promise<Answer>,
  onDone: (answer: Answer) => void,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: async (answer) => {
      await queryClient.invalidateQueries();
      onDone(answer);
    },
  });
}
