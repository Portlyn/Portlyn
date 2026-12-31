import { describe, expect, it } from "vitest";

import { evaluate, type ExplainResponse, type ExplainStep } from "@/components/access-tester/checks";
import type { Service } from "@/lib/types";

const service = (values: Partial<Service> = {}) =>
  ({ enabled: true, allowed_countries: [], blocked_countries: [], ...values }) as Service;
const response = (steps: ExplainStep[] = [], allowed = false, decision = "deny_unauthenticated"): ExplainResponse => ({
  service_id: 1,
  allowed,
  decision,
  steps
});
const nothing = { email: "", address: "" };
const text = (name: string, status: string, message: string, asked = nothing) =>
  evaluate(service(), response([{ name, status, message }]), asked).checks[0].text;

describe("checks", () => {
  it("tells a missing user from an unknown one", () => {
    const message = "Provide a user_email to evaluate authenticated access.";
    expect(text("user_resolved", "fail", message)).toBe("Nobody is signed in");
    expect(text("user_resolved", "fail", message, { email: "a@b.example", address: "" })).toBe(
      "No account with the address a@b.example"
    );
    expect(text("user_resolved", "ok", "User found: a@b.example (role=viewer)")).toBe("a@b.example, viewer");
  });

  it("does not claim a result for a missing address", () => {
    expect(text("ip_blocklist", "ok", "Client IP is not on blocklist.")).toBe("Not checked without an address");
    expect(text("ip_allowlist", "fail", "Client IP does not match allowlist.")).toBe("Needs an address");
  });

  it("keeps the matching rule and unknown checks", () => {
    expect(text("access_rules", "fail", "Rule #2 (Office) denies the request.")).toBe("Rule #2 (Office) denies the request");
    const steps = [{ name: "country_check", status: "info", message: "Blocked \u2014 no country" }];
    expect(evaluate(service(), response(steps), nothing).checks).toEqual([
      { label: "Country check", tone: "off", text: "Blocked, no country" }
    ]);
  });
});

describe("decision", () => {
  it("explains known and unknown decisions", () => {
    expect(evaluate(service(), response(), nothing).text).toBe("The service needs a login.");
    expect(evaluate(service(), response([], false, "deny_new"), nothing).text).toBe("The request is denied.");
    expect(evaluate(service(), response([], true, "allowed"), nothing)).toMatchObject({ allowed: true, tone: "ok" });
  });

  it("denies a paused service", () => {
    expect(evaluate(service({ enabled: false }), response([], true, "allowed"), nothing)).toMatchObject({
      allowed: false,
      text: "The service is paused."
    });
  });

  it("names the limits that were not tested", () => {
    const result = evaluate(service({ allowed_countries: ["DE"], use_group_policy: true }), response([], true, "allowed"), nothing);
    expect(result).toMatchObject({ allowed: true, tone: "warn" });
    expect(result.checks.map((check) => check.label)).toEqual(["Countries", "Rules of the service group"]);
  });
});
