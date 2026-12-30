import { describe, expect, it } from "vitest";

import { landingPath, sanitizeNextPath } from "@/components/auth/next-path";

describe("next path after signing in", () => {
  it("keeps paths on this host", () => {
    expect(sanitizeNextPath(" /domains?tab=1#top ")).toBe("/domains?tab=1#top");
    expect(landingPath("/route-login?serviceId=1&continue=1", "viewer")).toBe("/route-login?serviceId=1&continue=1");
  });

  it("falls back to the start page of the role", () => {
    for (const next of [null, undefined, "", " ", "/"]) {
      expect(landingPath(next, "admin")).toBe("/overview");
      expect(landingPath(next, "viewer")).toBe("/services");
    }
  });

  it("refuses other hosts and odd characters", () => {
    for (const next of ["https://evil.example", "//evil.example", "/\\evil.example", "/\t/evil.example", "javascript:alert(1)", "services"]) {
      expect(sanitizeNextPath(next)).toBeNull();
      expect(landingPath(next, "admin")).toBe("/overview");
    }
  });
});
