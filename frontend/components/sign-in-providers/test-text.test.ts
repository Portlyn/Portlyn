import { describe, expect, it } from "vitest";

import { claimText, outcomeOf, roleOf } from "@/components/sign-in-providers/test-text";
import type { SignInTest } from "@/lib/sign-in-providers";

const test = { outcome: "signs_in", email: "lena@example.com", role: "viewer", last_admin: false } as SignInTest;

describe("the result of a test", () => {
  it("says what would happen", () => {
    expect(outcomeOf(test)).toEqual({ tone: "ok", title: "Signs in as lena@example.com" });
    expect(outcomeOf({ ...test, outcome: "waits" }).tone).toBe("wait");
    expect(outcomeOf({ ...test, outcome: "refused", reason: "no_account" }).text).toContain("nobody new");
  });

  it("points out a change of the role", () => {
    expect(roleOf({ ...test, role_before: "viewer" })).toBe("Viewer");
    expect(roleOf({ ...test, role: "admin", role_before: "viewer" })).toBe("Admin, until now Viewer");
    expect(roleOf({ ...test, role: "admin", role_before: "admin", last_admin: true })).toContain("no other");
  });

  it("writes claims as text", () => {
    expect(claimText(["a", "b"])).toBe("a, b");
    expect(claimText({ roles: ["a"] })).toBe('{"roles":["a"]}');
    expect(claimText(false)).toBe("false");
    expect(claimText([])).toBe("Empty");
  });
});
