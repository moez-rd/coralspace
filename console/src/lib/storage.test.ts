import { expect, test } from "bun:test";
import { shortKey, storageName } from "#/lib/storage.ts";

test("the built-in storage has no name of its own", () => {
  expect(storageName({ kind: "built_in" })).toBe("Built-in");
  expect(storageName({ kind: "s3", name: "aws_eu" })).toBe("aws_eu");
});

test("a long access key id is shortened", () => {
  expect(shortKey("AKIAIOSFODNN7EXAMPLE")).toBe("AKIA…MPLE");
  expect(shortKey("coralspace")).toBe("coralspace");
});
