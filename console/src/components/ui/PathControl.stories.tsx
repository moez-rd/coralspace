import { useState } from "react";
import { cn } from "#/lib/cn";
import preview from "#.storybook/preview";
import { Field } from "./Field";
import { Input } from "./Input";
import { GROUP_PART } from "./InputGroup";
import { PathControl } from "./PathControl";
import { Select } from "./Select";

function Destination({ error }: { error?: string }) {
  const [catalog, setCatalog] = useState("raw");
  return (
    <Field label="Catalog / Namespace" hint="A new namespace is created on the first run." error={error}>
      <PathControl>
        <Select
          aria-label="Catalog"
          className={GROUP_PART}
          value={catalog}
          onValueChange={setCatalog}
          options={[
            { value: "raw", label: "Raw" },
            { value: "mart", label: "Mart" },
          ]}
        />
        <Input className={cn(GROUP_PART, "w-full")} defaultValue="shop" />
      </PathControl>
    </Field>
  );
}

const meta = preview.meta({ render: () => <Destination /> });

export const Default = meta.story();

export const WithError = meta.story({ render: () => <Destination error="Enter the namespace." /> });
