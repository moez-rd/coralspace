import { createFileRoute } from "@tanstack/react-router";
import { ObjectAccess } from "#/components/ObjectAccess";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace/$table/access")({
  component: Access,
});

function Access() {
  const { catalog, namespace, table } = Route.useParams();
  return <ObjectAccess object={`${catalog}.${namespace}.${table}`} />;
}
