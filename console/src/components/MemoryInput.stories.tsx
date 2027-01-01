import { useState } from "react";
import preview from "#.storybook/preview";
import { MemoryInput } from "./MemoryInput";
import { Field } from "./ui/Field";

const meta = preview.meta({
  title: "Components/MemoryInput",
  component: MemoryInput,
  args: { value: "", onValueChange: () => {} },
  render: function InField(args) {
    const [value, setValue] = useState(args.value);
    return (
      <Field label="Memory" className="w-80">
        <MemoryInput {...args} value={value} onValueChange={setValue} />
      </Field>
    );
  },
});

export const Filled = meta.story({ args: { value: "8 GiB" } });
export const WithFallback = meta.story({ args: { fallback: "512 MiB" } });
