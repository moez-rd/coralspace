import { expect, test } from "bun:test";
import { signInOutcome, signInUrl } from "#/lib/signIn.ts";

test("the sign-in link keeps the page the user wanted, whole", () => {
  expect(signInUrl("/alpha/runs?state=failed&page=2")).toBe(
    "/auth/login?next=%2Falpha%2Fruns%3Fstate%3Dfailed%26page%3D2",
  );
  expect(signInUrl(undefined)).toBe("/auth/login");
});

test("an outcome has a text, and an unknown one shows nothing", () => {
  expect(signInOutcome("email-unverified")?.text).toContain("not verified");
  expect(signInOutcome("toString")).toBeUndefined();
  expect(signInOutcome(undefined)).toBeUndefined();
});
