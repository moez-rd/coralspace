import type { ReactNode } from "react";
import { Banner } from "#/components/ui/Banner";
import { EmptyState } from "#/components/ui/EmptyState";
import { TARGETS, type TargetKind } from "#/lib/targets.ts";

export function OwnersOnly({ kind }: { kind: TargetKind }) {
  return (
    <div className="px-8 pt-10">
      <Banner tone="info">Only owners create and change {kind}s.</Banner>
    </div>
  );
}

export function TargetNotFound({ kind }: { kind: TargetKind }) {
  return (
    <div className="px-8 pt-10">
      <EmptyState title={`${TARGETS[kind].one} not found`}>
        It may have been deleted, or have another name now.
      </EmptyState>
    </div>
  );
}

export function NoWrite({ account, object, children }: { account: string; object: string; children?: ReactNode }) {
  return (
    <Banner tone="warn" className="mb-0" title={`${account} has no write on ${object}`}>
      Its runs will fail. {children}
    </Banner>
  );
}
