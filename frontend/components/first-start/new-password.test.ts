import { expect, it } from "vitest";

import { newPasswordProblem } from "@/components/first-start/new-password";

it("accepts what the server can store", () => {
  expect(newPasswordProblem("short")).toBe("At least 8 characters");
  expect(newPasswordProblem("long enough")).toBeNull();
  expect(newPasswordProblem("a".repeat(72))).toBeNull();
  expect(newPasswordProblem("ü".repeat(40))).toBe("At most 72 characters");
});
