import { useNavigate } from "@tanstack/react-router";
import { type Run, runAgain, runIngestion, runTransformation } from "#/api";
import { useProject, useProjectChange } from "#/lib/project.ts";
import type { Use } from "#/lib/targets.ts";
import { toast } from "#/lib/toast";

/** Starts a run, and opens its page. */
function useStart<Input>(start: (project: string, input: Input) => Promise<{ data: Run }>) {
  const { name: project } = useProject();
  const navigate = useNavigate();
  const change = useProjectChange(
    (input: Input) => start(project, input),
    ({ data: { number } }) => {
      toast.add({ title: `Run #${number} queued.` });
      void navigate({ to: "/p/$project/runs/$run", params: { project, run: String(number) } });
    },
  );
  return {
    isPending: change.isPending,
    start: (input: Input) =>
      change.mutate(input, { onError: ({ message }) => toast.add({ type: "error", title: message }) }),
  };
}

export const useRunNow = () =>
  useStart((project, { kind, name }: Use) =>
    (kind === "ingestion" ? runIngestion : runTransformation)({ path: { project, name } }),
  );

export const useRunAgain = () => useStart((project, run: number) => runAgain({ path: { project, run } }));
