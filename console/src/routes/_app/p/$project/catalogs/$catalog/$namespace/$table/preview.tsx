import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { QueryFailure } from "#/components/QueryFailure";
import { Button } from "#/components/ui/Button";
import { DataGrid } from "#/components/ui/DataGrid";
import { previewQuery } from "#/lib/api.ts";

export const Route = createFileRoute("/_app/p/$project/catalogs/$catalog/$namespace/$table/preview")({
  component: Preview,
});

function Preview() {
  const { project, catalog, namespace, table } = Route.useParams();
  const { data, error, isFetching, refetch } = useQuery(previewQuery(project, catalog, namespace, table));
  if (isFetching) {
    return (
      <p role="status" className="m-0 text-muted">
        Reading rows…
      </p>
    );
  }
  if (error) {
    return (
      <QueryFailure error={error}>
        <Button type="button" variant="quiet" size="sm" className="mt-3" onClick={() => void refetch()}>
          Try again
        </Button>
      </QueryFailure>
    );
  }
  return (
    data && <DataGrid columns={data.columns} rows={data.rows} label="Preview" className="-mx-8 -mt-5 min-h-0 flex-1" />
  );
}
