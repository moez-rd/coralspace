import { useState } from "react";
import preview from "#.storybook/preview";
import { Field } from "./Field";
import { InputGroup, InputGroupInput, InputGroupSelect } from "./InputGroup";

const UNITS = [
  { value: "MiB", label: "MiB" },
  { value: "GiB", label: "GiB" },
];

const meta = preview.meta({
  component: Field,
  args: { label: "Memory", hint: "At most 8 GiB.", className: "w-80", children: null },
  render: function WithUnit(args) {
    const [unit, setUnit] = useState("GiB");
    return (
      <Field {...args}>
        <InputGroup>
          <InputGroupInput defaultValue="2" />
          <InputGroupSelect aria-label="Unit" value={unit} onValueChange={setUnit} options={UNITS} />
        </InputGroup>
      </Field>
    );
  },
});

export const Default = meta.story();

export const Invalid = meta.story({ args: { error: "It can be 8 GiB at most." } });
