import { expect, test } from "bun:test";
import type { Tool } from "#/api";
import { linesOf, parameterFields, shownParameters, startValues, valuesToSend } from "#/lib/parameters.ts";

const parameters: Tool["parameters"] = {
  type: "object",
  required: ["tables"],
  properties: {
    tables: { type: "array", items: { type: "string" }, description: "The tables to load." },
    write_mode: { type: "string", enum: ["append", "replace"], default: "append" },
    batch: { type: "integer", default: 1000 },
    limit: { type: "integer" },
    strict: { type: "boolean" },
    select: { type: "string" },
    schema: { type: "string", default: "public" },
  },
};

test("a form has a labelled field for each parameter, in the order of the schema", () => {
  const fields = parameterFields(parameters);
  expect(fields.map(({ label }) => label)).toEqual([
    "Tables",
    "Write mode",
    "Batch",
    "Limit",
    "Strict",
    "Select",
    "Schema",
  ]);
  expect(fields[0]).toMatchObject({
    name: "tables",
    type: "array",
    required: true,
    description: "The tables to load.",
  });
  expect(fields[1]).toMatchObject({ type: "string", enum: ["append", "replace"], required: false });
});

test("a new form starts with the defaults", () => {
  expect(startValues(parameters)).toEqual({
    tables: [],
    write_mode: "append",
    batch: 1000,
    limit: "",
    strict: false,
    select: "",
    schema: "public",
  });
});

test("a form of saved values keeps them, and drops those of a parameter that is gone", () => {
  const values = startValues(parameters, { tables: ["orders"], batch: 0, strict: true, schema: "", gone: 1 });
  expect(values).toMatchObject({ tables: ["orders"], batch: 0, strict: true, schema: "", write_mode: "append" });
  expect(values).not.toHaveProperty("gone");
});

test("what is left empty is not sent", () => {
  const values = { ...startValues(parameters), tables: ["orders"] };
  expect(valuesToSend(parameters, values)).toEqual({
    tables: ["orders"],
    write_mode: "append",
    batch: 1000,
    strict: false,
    schema: "public",
  });
});

test("a text that is emptied is sent when its default would take its place", () => {
  expect(valuesToSend(parameters, { ...startValues(parameters), schema: "" })).toHaveProperty("schema", "");
});

test("an integer is sent as a number", () => {
  expect(valuesToSend(parameters, { ...startValues(parameters), limit: "0", batch: "50" })).toMatchObject({
    limit: 0,
    batch: 50,
  });
});

test("a list is a line for each value, without blank ones", () => {
  expect(linesOf(" public.orders \n\n  public.items\r\n")).toEqual(["public.orders", "public.items"]);
});

test("what was given shows in the order of the form, also what the tool does not take any more", () => {
  const given = { old_name: "x", batch: 10, tables: ["public.orders"], select: "" };
  expect(shownParameters(given, parameters).map(({ label }) => label)).toEqual(["Tables", "Batch", "Old name"]);
  expect(shownParameters(given).map(({ name }) => name)).toEqual(["old_name", "batch", "tables"]);
});
