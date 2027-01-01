import type { Tool, ToolParameter } from "#/api";

/** What a tool takes, or what an ingestion gives it. */
export type Values = Record<string, unknown>;

export interface ParameterField extends ToolParameter {
  name: string;
  label: string;
  required: boolean;
}

export function parameterFields({ properties, required }: Tool["parameters"]): ParameterField[] {
  return Object.entries(properties).map(([name, parameter]) => ({
    ...parameter,
    name,
    label: labelOf(name),
    required: required.includes(name),
  }));
}

/** Those with a value, in the order of the tool's form, then those that the tool does not take any more. */
export function shownParameters(values: Values, parameters?: Tool["parameters"]) {
  const names = new Set([...Object.keys(parameters?.properties ?? {}), ...Object.keys(values)]);
  return [...names].filter((name) => !isEmpty(values[name])).map((name) => ({ name, label: labelOf(name) }));
}

/** `write_mode` reads "Write mode". */
function labelOf(name: string) {
  const words = name.replaceAll("_", " ").trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

const EMPTY: Record<ToolParameter["type"], unknown> = { string: "", integer: "", boolean: false, array: [] };

/** What a form starts with: a value for every parameter that the tool has now. */
export function startValues(parameters: Tool["parameters"], saved: Values = {}): Values {
  return Object.fromEntries(
    parameterFields(parameters).map((field) => [field.name, saved[field.name] ?? field.default ?? EMPTY[field.type]]),
  );
}

/** Leaves out what is empty, but for a parameter with a default: left out, it would get that. */
export function valuesToSend(parameters: Tool["parameters"], values: Values): Values {
  return Object.fromEntries(
    parameterFields(parameters)
      .map(({ name, type }): [string, unknown] => {
        const value = values[name];
        return [name, type === "integer" && value !== "" ? Number(value) : value];
      })
      .filter(([name, value]) => !isEmpty(value) || parameters.properties[name]?.default !== undefined),
  );
}

export function linesOf(text: string) {
  return text
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line !== "");
}

export function isEmpty(value: unknown) {
  return value === undefined || value === "" || (Array.isArray(value) && value.length === 0);
}
