import { useSuspenseQuery } from "@tanstack/react-query";
import { type LinkProps, useParams } from "@tanstack/react-router";
import { meQuery } from "#/lib/api.ts";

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

/** For the pages of a project, which show only to its members. */
export function useProject() {
  const project = useCurrentProject();
  if (!project) throw new Error("This page is not in a project of the user");
  return project;
}
