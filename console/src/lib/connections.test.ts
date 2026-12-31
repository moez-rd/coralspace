import { expect, test } from "bun:test";
import type { Connection } from "#/api";
import { addressOf, fieldsOf, fieldsToSend, isMoved, newFields, secretToSend } from "#/lib/connections.ts";

const dates = { createdAt: "2026-12-31T10:00:00Z", changedAt: "2026-12-31T10:00:00Z" };
const shop: Connection = {
  name: "shop",
  kind: "postgres",
  postgres: { host: "db.example.test", port: 5432, database: "shop", user: "reader", sslmode: "verify-full", ca: "CA" },
  hasSecret: true,
  ...dates,
};
const models: Connection = {
  name: "models",
  kind: "git",
  git: { url: "https://git.example.test/shop/models.git", username: "x-access-token" },
  hasSecret: true,
  ...dates,
};
const typed = (value: string, remove = false) => ({ value, remove });

test("an unchanged form sends what is saved", () => {
  expect(fieldsToSend("postgres", fieldsOf(shop))).toEqual({ postgres: shop.postgres });
  expect(fieldsToSend("git", fieldsOf(models))).toEqual({ git: models.git });
  expect(secretToSend(typed(""), fieldsOf(shop), shop)).toBeUndefined();
  expect(secretToSend(typed(""), fieldsOf(models), models)).toBeUndefined();
});

test("a CA is sent only with a mode that verifies", () => {
  expect(fieldsToSend("postgres", { ...fieldsOf(shop), sslmode: "require" }).postgres).not.toHaveProperty("ca");
  expect(fieldsToSend("postgres", { ...fieldsOf(shop), ca: "" }).postgres).not.toHaveProperty("ca");
});

test("a new address or account does not keep the saved secret", () => {
  for (const change of [{ host: "other" }, { port: "5433" }, { database: "other" }, { user: "other" }]) {
    expect(isMoved({ ...fieldsOf(shop), ...change }, shop)).toBe(true);
  }
  expect(isMoved({ ...fieldsOf(shop), sslmode: "require", ca: "" }, shop)).toBe(false);
  expect(isMoved({ ...fieldsOf(models), username: "ana" }, models)).toBe(false);
  const moved = { ...fieldsOf(models), url: "https://git.example.test/shop/other.git" };
  expect(isMoved(moved, models)).toBe(true);
  expect(secretToSend(typed(""), moved, models)).toBe("");
  expect(secretToSend(typed("new"), moved, models)).toBe("new");
});

test("a saved token can be removed, and a new connection may have none", () => {
  expect(secretToSend(typed("", true), fieldsOf(models), models)).toBe("");
  expect(secretToSend(typed(""), newFields())).toBeUndefined();
});

test("an address names the database or the repository", () => {
  expect(addressOf(shop)).toBe("db.example.test:5432/shop");
  expect(addressOf(models)).toBe("https://git.example.test/shop/models.git");
});
