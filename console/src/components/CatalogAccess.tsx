import { useSuspenseQuery } from "@tanstack/react-query";
import { useState } from "react";
import { GiveGrant } from "#/components/GiveGrant";
import { LevelBadge } from "#/components/LevelBadge";
import { PrincipalIcon } from "#/components/PrincipalIcon";
import { Button } from "#/components/ui/Button";
import { grantsQuery, membersQuery } from "#/lib/api.ts";
import { useProject } from "#/lib/project.ts";

export function CatalogAccess({ catalog }: { catalog: string }) {
  const project = useProject();
  const { data: members } = useSuspenseQuery(membersQuery(project.name));
  const { data: grants } = useSuspenseQuery(grantsQuery(project.name));
  const [giving, setGiving] = useState(false);
  const owners = members.filter((member) => member.role === "owner").map((owner) => owner.name);
  const within = grants.filter(({ object }) => object === catalog || object.startsWith(`${catalog}.`));
  return (
    <section className="flex max-w-xl flex-col gap-3">
      <h2 className="m-0">Access</h2>
      <p className="m-0 text-muted text-sm">Owners reach everything: {owners.join(", ")}.</p>
      {within.length > 0 && (
        <ul className="m-0 flex list-none flex-col gap-2.5 p-0">
          {within.map(({ id, principal, object, level }) => (
            <li key={id} className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <PrincipalIcon {...principal} />
                  <span className="truncate">{principal.name}</span>
                </div>
                <div className="text-muted text-sm [overflow-wrap:anywhere]">
                  {object === catalog ? "here" : `on ${object} only`}
                </div>
              </div>
              <LevelBadge level={level} />
            </li>
          ))}
        </ul>
      )}
      {project.role === "owner" && (
        <Button type="button" variant="link" className="self-start text-sm" onClick={() => setGiving(true)}>
          Give a grant on {catalog}
        </Button>
      )}
      {giving && <GiveGrant on={catalog} onClose={() => setGiving(false)} />}
    </section>
  );
}
