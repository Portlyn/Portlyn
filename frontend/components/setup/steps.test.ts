import { describe, expect, it } from "vitest";

import { knownDomain, maySkipFactor, stepsFor } from "@/components/setup/steps";
import type { Domain, User } from "@/lib/types";

const user = (values: Partial<User>) => ({ role: "viewer", must_change_password: false, mfa_enabled: false, ...values }) as User;

describe("first setup", () => {
  it("asks invited viewers for the account only", () => {
    expect(stepsFor(user({ must_change_password: true }))).toEqual(["account"]);
  });

  it("takes admins through all steps when a second factor is required", () => {
    const admin = user({ role: "admin", must_change_password: true, mfa_required_for_role: true });
    expect(stepsFor(admin)).toEqual(["account", "factor", "domain"]);
    expect(stepsFor({ ...admin, must_change_password: false })).toEqual(["factor", "domain"]);
    expect(stepsFor({ ...admin, mfa_required_for_role: false })).toEqual(["account"]);
  });

  it("never lets a required second factor be skipped", () => {
    expect(maySkipFactor(user({ role: "admin", mfa_required_for_role: true }))).toBe(false);
    expect(maySkipFactor(user({ role: "admin", mfa_required_for_role: false }))).toBe(true);
    expect(maySkipFactor(user({}))).toBe(true);
  });
});

describe("domain of the installation", () => {
  const domains = ["example.org", "portlyn.example.com"].map((name, id) => ({ id, name }) as Domain);

  it("is the one of the dashboard", () => {
    expect(knownDomain(domains, "https://Portlyn.example.com")?.name).toBe("portlyn.example.com");
    expect(knownDomain(domains, "http://localhost")).toBeNull();
    expect(knownDomain([domains[0]], "http://localhost")?.name).toBe("example.org");
    expect(knownDomain([], "nonsense")).toBeNull();
  });
});
