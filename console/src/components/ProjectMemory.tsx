import { useSuspenseQuery } from "@tanstack/react-query";
import { Banner } from "#/components/ui/Banner";
import { Card } from "#/components/ui/Card";
import { Meter } from "#/components/ui/Meter";
import { projectMemoryQuery } from "#/lib/api.ts";
import { mib } from "#/lib/memory.ts";
import { useProject } from "#/lib/project.ts";

/** The project's memory quota, and what its running runs may take of it. */
export function ProjectMemory() {
  const { data: memory } = useSuspenseQuery(projectMemoryQuery(useProject().name));
  return (
    <Card className="mt-0 flex flex-col gap-4 [&>*]:m-0">
      <h2>Memory quota</h2>
      <p className="text-muted">
        What the project’s running runs may take together. Those that do not fit wait. Platform admins set it.
      </p>
      {mib(memory.quota) === 0 && (
        <Banner tone="warn" title="This project has no memory for runs">
          Ingestions and transformations cannot be saved or run until a platform admin gives it some.
        </Banner>
      )}
      <Meter label="Memory in use" value={mib(memory.inUse)} max={mib(memory.quota)}>
        {memory.inUse} of {memory.quota}
      </Meter>
    </Card>
  );
}
