import { expect, test } from "bun:test";
import { ApiError, apiError, fieldError, formError } from "#/lib/api.ts";

const conflict = { status: 409, statusText: "Conflict" };

test("a refused field shows its reason under that field only", () => {
  const error = apiError(conflict, {
    detail: "another project has this name",
    errors: [{ message: "another project has this name", location: "body.name" }],
  });
  expect(error).toBeInstanceOf(ApiError);
  expect(error.status).toBe(409);
  expect(fieldError(error, "name")).toBe("Another project has this name.");
  expect(fieldError(error, "displayName")).toBeNull();
  expect(formError(error, ["name", "displayName"])).toBeNull();
});

test("a refused field inside another shows its reason under its own name", () => {
  const error = apiError(conflict, { detail: "loopback", errors: [{ location: "body.postgres.host" }] });
  expect(fieldError(error, "host")).toBe("Loopback.");
  expect(formError(error, ["host"])).toBeNull();
});

test("a refused parameter of a tool shows under no field of the same name", () => {
  const error = apiError(conflict, { detail: "wrong", errors: [{ location: "body.parameters.name" }] });
  expect(fieldError(error, "parameters.name")).toBe("Wrong.");
  expect(fieldError(error, "name")).toBeNull();
});

test("an error of a field that the form does not have shows for the whole form", () => {
  const error = apiError(conflict, { detail: "taken", errors: [{ location: "body.other" }] });
  expect(formError(error, ["name"])).toBe(error);
});

test("an answer that is not the API's shows its status", () => {
  expect(apiError({ status: 502, statusText: "Bad Gateway" }, "<html>").message).toBe("502 Bad Gateway");
  expect(apiError({ status: 502, statusText: "" }, undefined).message).toBe("502");
});

test("a reason of DuckDB keeps its end", () => {
  const message = (detail: string) => apiError({ status: 400, statusText: "Bad Request" }, { detail }).message;
  expect(message("Catalog Error: Table x does not exist!")).toBe("Catalog Error: Table x does not exist!");
  expect(message("Parser Error: wrong\n\nLINE 1: x\n        ^")).toBe("Parser Error: wrong\n\nLINE 1: x\n        ^");
  expect(message("only one SELECT is allowed")).toBe("Only one SELECT is allowed.");
});
