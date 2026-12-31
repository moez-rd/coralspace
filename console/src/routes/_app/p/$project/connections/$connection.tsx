import { createFileRoute } from "@tanstack/react-router";
import { connectionQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/connections/$connection")({
  loader: ({ context, params }) => context.queryClient.fetchQuery(connectionQuery(params.project, params.connection)),
});
