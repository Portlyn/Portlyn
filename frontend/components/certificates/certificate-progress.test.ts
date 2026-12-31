import { describe, expect, it } from "vitest";

import { failureTitle, fixFor, progressOf } from "@/components/certificates/certificate-progress";
import type { Certificate, DomainDNS } from "@/lib/types";

const certificate = (more: Partial<Certificate>) =>
  ({
    domain_id: 1,
    primary_domain: "photos.example.com",
    sans: [],
    status: "failed",
    challenge_type: "http-01",
    failure_code: "",
    step: "",
    imported: false,
    dns_provider_id: null,
    expires_at: "0001-01-01T00:00:00Z",
    ...more
  }) as Certificate;

const dns = (more: Partial<DomainDNS> = {}) =>
  [{ domain_id: 1, records: [{ type: "A", name: "example.com", value: "203.0.113.5" }], dns_provider_id: null, creates_records: false, suggested_provider_type: "hetzner", ...more }] as DomainDNS[];

const states = (more: Partial<Certificate>) => progressOf(certificate(more)).map((step) => step.state);

describe("progress of a certificate", () => {
  it("follows the steps of the hub", () => {
    expect(states({ status: "pending" })).toEqual(["wait", "off", "off"]);
    expect(states({ status: "pending", step: "reach" })).toEqual(["ok", "wait", "off"]);
    expect(states({ status: "pending", step: "order" })).toEqual(["ok", "ok", "wait"]);
    expect(states({ status: "pending", step: "order", challenge_type: "dns-01" })).toEqual(["wait", "off"]);
    expect(states({ status: "pending", step: "wait", challenge_type: "dns-01" })).toEqual(["ok", "wait"]);
  });

  it("stops at the step that failed", () => {
    expect(states({ failure_code: "no_record" })).toEqual(["bad", "off", "off"]);
    expect(states({ failure_code: "not_reachable" })).toEqual(["ok", "bad", "off"]);
    expect(states({ failure_code: "rate_limited" })).toEqual(["ok", "ok", "bad"]);
    expect(states({ failure_code: "provider_refused", challenge_type: "dns-01" })).toEqual(["bad", "off"]);
    expect(states({ failure_code: "not_propagated", challenge_type: "dns-01" })).toEqual(["ok", "bad"]);
  });

  it("has nothing to show for a certificate that is there", () => {
    const later = new Date(Date.now() + 60 * 86_400_000).toISOString();
    expect(states({ status: "issued", expires_at: later })).toEqual([]);
    expect(states({ status: "expiring_soon", imported: true, expires_at: later })).toEqual([]);
  });
});

describe("the button that helps", () => {
  it("creates the record where the hub can", () => {
    expect(fixFor(certificate({ failure_code: "no_record" }), dns({ creates_records: true, dns_provider_id: 4 }))).toEqual({
      kind: "records",
      label: "Create the record",
      domainID: 1,
      names: ["photos.example.com"],
      replace: false
    });
    expect(fixFor(certificate({ failure_code: "points_elsewhere" }), dns({ creates_records: true }))).toMatchObject({ replace: true });
    expect(fixFor(certificate({ failure_code: "no_record" }), dns())).toMatchObject({ kind: "link", href: "/domains?id=1" });
    expect(fixFor(certificate({ failure_code: "no_record" }), dns({ creates_records: true, records: [] }))).toMatchObject({ kind: "link" });
  });

  it("goes over DNS when nobody can reach the server", () => {
    expect(fixFor(certificate({ failure_code: "not_reachable" }), dns({ dns_provider_id: 4 }))).toEqual({ kind: "use-dns", label: "Use DNS instead", providerID: 4 });
    expect(fixFor(certificate({ failure_code: "not_reachable" }), dns())).toMatchObject({ href: "/dns-providers?new=hetzner" });
  });

  it("offers nothing where only waiting helps", () => {
    expect(fixFor(certificate({ failure_code: "rate_limited" }), dns())).toBeNull();
    expect(failureTitle(certificate({ failure_code: "something new" }))).toBe("The certificate could not be issued");
  });
});
