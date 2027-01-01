import type { ProjectPage } from "#/lib/project.ts";
import preview from "#.storybook/preview";
import { withRouter } from "#.storybook/router";
import { SetupChecklist } from "./SetupChecklist";

const STEPS = [
  {
    title: "Create a catalog",
    hint: "Where tables live.",
    done: true,
    to: "/p/$project/catalogs/new-catalog" as ProjectPage,
  },
  {
    title: "Add a connection",
    hint: "A PostgreSQL database to load from, or a Git repository with dbt models.",
    done: false,
    to: "/p/$project/connections/new-connection" as ProjectPage,
  },
  {
    title: "Create a service account",
    hint: "Runs act as one; clients outside sign in with one.",
    done: false,
    to: "/p/$project/access/service-accounts" as ProjectPage,
  },
];

const meta = preview.meta({
  title: "Components/SetupChecklist",
  component: SetupChecklist,
  decorators: [withRouter("/p/sales")],
  args: { project: { name: "sales", displayName: "Sales analytics" }, steps: STEPS },
});

export const Started = meta.story({});
export const NoSteps = meta.story({ args: { steps: [] } });
