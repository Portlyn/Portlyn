import { describe, expect, it } from "vitest";

import { accessPayload, accessProblem, authPolicyOf, draftOf, effectiveSource, policyBesideGroup, sourceOfService, whoOf, whoText } from "@/lib/service-access";
import type { Service } from "@/lib/types";

const base = { access_mode: "authenticated", allowed_roles: [], allowed_groups: [], access_method: "session", access_method_config: {} } as Partial<Service>;
const names = new Map([[3, "Family"]]);
const roundTrip = (service: Partial<Service>) => accessPayload(draftOf(sourceOfService(service)));

describe("service access", () => {
  it("tells the kinds apart", () => {
    expect(whoOf({ mode: "public", method: "session" })).toBe("public");
    expect(whoOf({ mode: "public", method: "pin" })).toBe("pin");
    expect(whoOf({ mode: "public", method: "oidc_only" })).toBe("account");
    expect(whoOf({ mode: "restricted", method: "oidc_only" })).toBe("members");
    expect(whoOf({ mode: "authenticated", method: "" })).toBe("account");
  });

  it("keeps every kind when nothing is changed", () => {
    expect(roundTrip({ ...base, access_mode: "public" }).policy.access_mode).toBe("public");
    expect(roundTrip({ ...base, access_mode: "restricted", allowed_roles: ["admin"], allowed_groups: [3] })).toMatchObject({
      policy: { access_mode: "restricted", allowed_roles: ["admin"], allowed_groups: [3] },
      method: "session"
    });
    expect(roundTrip({ ...base, access_method: "oidc_only" }).method).toBe("oidc_only");
    const chosen = { ...base, access_method: "oidc_only" as const, access_method_config: { provider_ids: [3], client_cert: "required" as const } };
    expect(roundTrip(chosen).config).toEqual({ provider_ids: [3], client_cert: "required" });
    expect(roundTrip({ ...base, access_method: "email_code", access_method_config: { allowed_email_domain: "example.com" } }).config).toEqual({
      allowed_email_domain: "example.com",
      client_cert: ""
    });
    expect(roundTrip({ ...base, access_method: "email_code", access_method_config: { allowed_emails: ["a@example.com"] } }).config).toEqual({
      allowed_emails: ["a@example.com"],
      client_cert: ""
    });
    expect(roundTrip({ ...base, access_method: "client_cert" })).toMatchObject({ policy: { access_mode: "authenticated" }, method: "client_cert" });
    expect(roundTrip({ ...base, access_method_config: { client_cert: "required" } }).config.client_cert).toBe("required");
  });

  it("does not open a public service that needs a certificate", () => {
    const kept = roundTrip({ ...base, access_mode: "public", access_method_config: { client_cert: "required" } });
    expect(kept).toMatchObject({ policy: { access_mode: "authenticated" }, method: "client_cert" });
  });

  it("keeps the people whose certificates count", () => {
    const named = { ...base, access_mode: "restricted" as const, access_method: "client_cert" as const, allowed_users: [5] };
    expect(roundTrip(named).policy).toMatchObject({ access_mode: "restricted", allowed_users: [5] });
  });

  it("names the certificate next to the sign-in", () => {
    const text = (service: Partial<Service>) => whoText(sourceOfService({ ...base, ...service }), names);
    expect(text({ access_method: "client_cert" })).toBe("Device certificate");
    expect(text({ access_method_config: { client_cert: "required" } })).toBe("Signed in and certificate");
    expect(text({ access_method: "pin", access_method_config: { client_cert: "accepted" } })).toBe("PIN or certificate");
  });

  it("never widens access with a leftover choice", () => {
    const draft = { ...draftOf(sourceOfService(base)), who: "account" as const, members: ["group:3"] };
    expect(accessPayload(draft).policy).toMatchObject({ access_mode: "authenticated", allowed_groups: [] });
    expect(accessPayload({ ...draft, who: "pin", sso: true }).method).toBe("pin");
    expect(accessPayload({ ...draft, who: "public", sso: true }).method).toBe("session");
  });

  it("does not send an unchanged pin", () => {
    const draft = draftOf(sourceOfService({ ...base, access_method: "pin", access_method_config: { pin_configured: true, hint: "Birthday" } }));
    expect(accessPayload(draft).config).toEqual({ hint: "Birthday", client_cert: "" });
    expect(accessProblem(draft, true)).toEqual({});
    expect(accessProblem(draft, false)).toHaveProperty("pin");
  });

  it("finds incomplete drafts", () => {
    const draft = draftOf(sourceOfService(base));
    expect(accessProblem({ ...draft, who: "members" }, false)).toHaveProperty("members");
    expect(accessProblem({ ...draft, who: "email", emails: ["a@example.com", "example.com"] }, false)).toHaveProperty("emails");
  });

  it("describes access in words", () => {
    expect(whoText(sourceOfService({ ...base, access_mode: "restricted", allowed_groups: [3], allowed_roles: ["admin"] }), names)).toBe("Admins, Family");
    expect(whoText(sourceOfService({ ...base, access_mode: "restricted" }), names)).toBe("Nobody");
  });

  it("uses the policy of the service group when that is chosen", () => {
    const service = {
      ...base,
      use_group_policy: true,
      service_groups: [{ default_access_policy: { access_mode: "restricted", allowed_roles: [], allowed_groups: [3], allowed_service_groups: [] }, access_method: "session" }]
    } as unknown as Service;
    expect(whoText(effectiveSource(service), names)).toBe("Family");
  });

  it("keeps single people next to groups", () => {
    const service = { ...base, access_mode: "restricted", allowed_groups: [3], allowed_users: [5, 6] } as Partial<Service>;
    const people = new Map([[5, "Lena"]]);
    expect(roundTrip(service).policy).toMatchObject({ allowed_groups: [3], allowed_users: [5, 6] });
    expect(accessPayload({ ...draftOf(sourceOfService(service)), who: "account" }).policy.allowed_users).toEqual([]);
    expect(whoText(sourceOfService(service), names)).toBe("Family, 2 people");
    expect(whoText(sourceOfService(service), names, people)).toBe("Family, Lena, Person 6");
    expect(authPolicyOf({ access_mode: "restricted", allowed_roles: ["admin"], allowed_groups: [], allowed_service_groups: [], allowed_users: [5] })).toBe(
      "authenticated"
    );
  });

  it("adds people to the policy of the service group", () => {
    const service = {
      ...base,
      allowed_users: [5],
      use_group_policy: true,
      service_groups: [{ default_access_policy: { access_mode: "restricted", allowed_roles: [], allowed_groups: [3], allowed_service_groups: [], allowed_users: [5, 7] } }]
    } as unknown as Service;
    expect(effectiveSource(service).users).toEqual([5, 7]);
    const draft = draftOf(sourceOfService(service), true);
    expect(policyBesideGroup(service, { ...draft, members: [...draft.members, "user:9"] })).toMatchObject({
      access_mode: "authenticated",
      allowed_users: [5, 9]
    });
    expect(policyBesideGroup(service).allowed_users).toEqual([]);
  });

  it("derives the old field", () => {
    expect(authPolicyOf({ access_mode: "restricted", allowed_roles: ["admin"], allowed_groups: [], allowed_service_groups: [] })).toBe("admin_only");
    expect(authPolicyOf({ access_mode: "restricted", allowed_roles: ["admin"], allowed_groups: [1], allowed_service_groups: [] })).toBe("authenticated");
  });
});
