import type { ReactNode } from "react";
import { Banner } from "#/components/ui/Banner";
import { ApiError } from "#/lib/api.ts";
import { splitReason } from "#/lib/sql.ts";

const TITLES: Record<number, string> = { 403: "Refused", 503: "Busy", 504: "Time limit reached" };

/** Why SQL has no result. */
export function QueryFailure({ error, children }: { error: Error; children?: ReactNode }) {
  const status = error instanceof ApiError ? error.status : 0;
  const { reason, excerpt } = splitReason(error.message);
  return (
    <Banner tone={status === 503 ? "warn" : "fail"} role="alert" title={TITLES[status] ?? "The query failed"}>
      <p className="m-0 whitespace-pre-wrap [overflow-wrap:anywhere]">{reason}</p>
      {/* A mark under the SQL says where: only letters of one width keep it there. */}
      {excerpt && (
        <pre className="mt-2 mb-0 overflow-x-auto border-0 bg-transparent p-0 font-mono text-code">{excerpt}</pre>
      )}
      {children}
    </Banner>
  );
}
