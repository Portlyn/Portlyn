import { describe, expect, it } from "vitest";

import { evaluate, type ExplainResponse, type ExplainStep } from "@/components/access-tester/checks";

const response = (steps: ExplainStep[] = [], allowed = false, decision = "deny_unauthenticated"): ExplainResponse => ({
  service_id: 1,
  allowed,
  decision,
  steps
});
const nothing = { email: "", address: "" };
const text = (name: string, status: string, message: string, asked = nothing) =>
  evaluate(response([{ name, status, message }]), asked).checks[0].text;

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

  it("tells what replaces the sign-in", () => {
    expect(text("service_key", "ok", "Key Phone is valid.")).toBe("Phone is valid");
    expect(text("service_key", "fail", "Keys do not work during a lockdown.")).toBe("Keys do not work during a lockdown");
    expect(text("shared_link", "ok", "The visitor came with a shared link.")).toBe("Lets the visitor in");
    expect(text("shared_link", "info", "Shared links do not work during a lockdown.")).toBe("Does not work during a lockdown");
    expect(text("shared_link", "info", "Shared links do not open SSH and VNC services.")).toBe("Does not open SSH and VNC");
  });

  it("keeps the matching rule and unknown checks", () => {
    expect(text("access_rules", "fail", "Rule #2 (Office) denies the request.")).toBe("Rule #2 (Office) denies the request");
    const steps = [{ name: "country_check", status: "info", message: "Blocked \u2014 no country" }];
    expect(evaluate(response(steps), nothing).checks).toEqual([
      { label: "Country check", tone: "off", text: "Blocked, no country" }
    ]);
  });
});

describe("decision", () => {
  it("explains known and unknown decisions", () => {
    expect(evaluate(response(), nothing).text).toBe("The service needs a login.");
    expect(evaluate(response([], false, "deny_new"), nothing).text).toBe("The request is denied.");
    expect(evaluate(response([], true, "allowed"), nothing)).toMatchObject({ allowed: true, tone: "ok" });
  });

  it("denies a paused service", () => {
    const steps = [{ name: "service_enabled", status: "fail", message: "Service is paused." }];
    expect(evaluate(response(steps, false, "deny_paused"), nothing)).toMatchObject({
      allowed: false,
      text: "The service is paused.",
      checks: [{ label: "Paused", tone: "bad", text: "No request is answered" }]
    });
  });

  it("names the country and the operator", () => {
    expect(text("country", "ok", "Country DE is allowed.")).toBe("Germany is allowed");
    expect(text("country", "fail", "Country XK is not allowed.")).toBe("Kosovo is not allowed");
    expect(text("country", "fail", "Country unknown is not allowed.")).toBe("Not known, refused");
    expect(text("operator", "fail", "Operator Example Net (AS64500) is not allowed.")).toBe("Example Net (AS64500) is not allowed");
    expect(text("country", "ok", "Local addresses are not subject to this rule.")).toBe("Does not apply to local addresses");
    expect(text("country", "fail", "No country database is loaded, requests are refused.")).toBe("The country database is not loaded");
    expect(evaluate(response([], false, "deny_operator"), nothing).text).toBe("The network operator of the address is blocked.");
  });
});
