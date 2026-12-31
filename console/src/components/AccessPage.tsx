import type { ComponentProps } from "react";
import { ListPage } from "#/components/ListPage";
import type { TabLink } from "#/components/ui/Tabs";
import { useProject } from "#/lib/project.ts";

export function AccessPage<T>(list: Omit<ComponentProps<typeof ListPage<T>>, "breadcrumb" | "title" | "tabs">) {
  const project = useProject();
  const params = { project: project.name };
  const accounts: TabLink = { label: "Service accounts", to: "/p/$project/access/service-accounts", params };
  return (
    <ListPage
      breadcrumb={[{ label: project.displayName, to: "/p/$project", params }, { label: "Access" }]}
      title="Access"
      tabs={[
        { label: "Members", to: "/p/$project/access/members", params },
        ...(project.role === "owner" ? [accounts] : []),
        { label: "Grants", to: "/p/$project/access/grants", params },
      ]}
      {...list}
    />
  );
}
