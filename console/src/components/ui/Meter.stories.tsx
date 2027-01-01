import preview from "#.storybook/preview";
import { Meter } from "./Meter";

const meta = preview.meta({ title: "UI/Meter", component: Meter });

export const Part = meta.story({ args: { label: "Memory in use", value: 6, max: 8, children: "6 GiB of 8 GiB" } });
export const Empty = meta.story({ args: { label: "Memory in use", value: 0, max: 8, children: "0 GiB of 8 GiB" } });
export const Over = meta.story({
  args: { label: "Given to projects", value: 20, max: 16, children: "20 GiB of 16 GiB" },
});
