import { createFileRoute, redirect } from "@tanstack/react-router";

export const Route = createFileRoute("/_app/p/$project/access/")({
  beforeLoad: ({ params }) => {
    throw redirect({ to: "/p/$project/access/members", params, replace: true });
  },
});
