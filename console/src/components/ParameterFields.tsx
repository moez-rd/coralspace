import { useState } from "react";
import type { Tool } from "#/api";
import { Checkbox } from "#/components/ui/Checkbox";
import { Field } from "#/components/ui/Field";
import { Input, Textarea } from "#/components/ui/Input";
import { Select } from "#/components/ui/Select";
import { linesOf, type ParameterField, parameterFields, type Values } from "#/lib/parameters.ts";

/** A form's fields for what a tool takes, as its declaration says. */
export function ParameterFields({
  parameters,
  values,
  onChange,
  error,
}: {
  parameters: Tool["parameters"];
  values: Values;
  onChange: (values: Values) => void;
  error: (name: string) => string | null;
}) {
  return parameterFields(parameters).map((field) => (
    <Parameter
      key={field.name}
      field={field}
      value={values[field.name]}
      onChange={(value) => onChange({ ...values, [field.name]: value })}
      error={error(field.name)}
    />
  ));
}

function Parameter({
  field,
  value,
  onChange,
  error,
}: {
  field: ParameterField;
  value: unknown;
  onChange: (value: unknown) => void;
  error: string | null;
}) {
  const { type, label, description, required } = field;
  if (type === "boolean") {
    return (
      <div>
        <Checkbox checked={value === true} onCheckedChange={onChange}>
          {label}
        </Checkbox>
        {description && <p className="m-0 text-muted text-sm">{description}</p>}
        {error && <p className="m-0 text-danger text-sm">{error}</p>}
      </div>
    );
  }
  if (type === "array") {
    return (
      <ListField
        field={field}
        value={Array.isArray(value) ? value.map(String) : []}
        onChange={onChange}
        error={error}
      />
    );
  }
  if (field.enum) {
    const options = field.enum.map((option) => ({ value: option, label: option }));
    return (
      <Field label={label} hint={description} error={error}>
        <Select
          value={String(value)}
          onValueChange={onChange}
          options={required || field.default !== undefined ? options : [{ value: "", label: "none" }, ...options]}
          placeholder="Pick one"
        />
      </Field>
    );
  }
  if (type === "integer") {
    const isNeeded = required || field.default !== undefined;
    return (
      <Field label={label} hint={description} error={error} optional={!isNeeded}>
        <Input
          type="number"
          step={1}
          required={isNeeded}
          value={String(value)}
          onChange={(event) => onChange(event.target.value)}
        />
      </Field>
    );
  }
  return (
    <Field label={label} hint={description} error={error} optional={!required}>
      <Input
        required={required}
        autoComplete="off"
        value={String(value)}
        onChange={(event) => onChange(event.target.value)}
      />
    </Field>
  );
}

function ListField({
  field: { label, description, required },
  value,
  onChange,
  error,
}: {
  field: ParameterField;
  value: string[];
  onChange: (value: string[]) => void;
  error: string | null;
}) {
  // As typed: the values alone would lose the line that was just begun.
  const [text, setText] = useState(value.join("\n"));
  return (
    <Field
      label={label}
      hint={[description, "One on each line."].filter(Boolean).join(" ")}
      error={error}
      optional={!required}
    >
      <Textarea
        rows={4}
        required={required}
        spellCheck={false}
        value={text}
        onChange={(event) => {
          setText(event.target.value);
          onChange(linesOf(event.target.value));
        }}
      />
    </Field>
  );
}
