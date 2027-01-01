import { createFileRoute } from "@tanstack/react-router";
import { targetQuery, toolsQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/ingestions/$name")({
  loader: ({ context: { queryClient }, params: { project, name } }) =>
    Promise.all([
      queryClient.fetchQuery(targetQuery(project, "ingestion", name)),
      queryClient.fetchQuery(toolsQuery(project)),
    ]),
});
