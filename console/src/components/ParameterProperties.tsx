import { useId, useState } from "react";
import type { Tool } from "#/api";
import { Button } from "#/components/ui/Button";
import { Property } from "#/components/ui/Properties";
import { isEmpty, parameterFields, type Values } from "#/lib/parameters.ts";

const FIRST = 5;

/** What a tool is given, under the labels of its form and without what is empty. Goes inside `Properties`. */
export function ParameterProperties({ parameters, values }: { parameters: Tool["parameters"]; values: Values }) {
  return parameterFields(parameters)
    .filter(({ name }) => !isEmpty(values[name]))
    .map(({ name, label }) => {
      const value = values[name];
      if (Array.isArray(value)) return <ListProperty key={name} label={label} items={value.map(String)} />;
      return (
        <Property key={name} label={label}>
          {typeof value === "boolean" ? (value ? "Yes" : "No") : String(value)}
        </Property>
      );
    });
}

function ListProperty({ label, items }: { label: string; items: string[] }) {
  const [all, setAll] = useState(false);
  const id = useId();
  return (
    <Property
      label={label}
      note={
        items.length > FIRST && (
          <Button type="button" variant="link" aria-expanded={all} aria-controls={id} onClick={() => setAll(!all)}>
            {all ? "Show fewer" : `Show all ${items.length}`}
          </Button>
        )
      }
    >
      <div id={id} className={all ? "max-h-60 overflow-y-auto" : undefined} tabIndex={all ? 0 : undefined}>
        {(all ? items : items.slice(0, FIRST)).map((item, index) => (
          <div key={index}>{item}</div>
        ))}
      </div>
    </Property>
  );
}
