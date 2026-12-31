import { describe, expect, it } from "vitest";

import { fixOf, limitFields, limitsOf, placeText, type Refusal, refusalText, sameLimits } from "@/lib/limits";

const visitor = { ip: "203.0.113.7", country: "FR", asn: 64500, operator: "Example Net" };
const refused = (reason: string): Refusal => ({ ...visitor, reason });

describe("refusalText", () => {
  it("names the limit, the country and the operator", () => {
    expect(refusalText(refused("country_not_allowed"))).toBe("France is not in the allowed countries");
    expect(refusalText({ ...refused("blocked_country"), country: "XK" })).toBe("Kosovo is blocked");
    expect(refusalText(refused("blocked_operator"))).toBe("Example Net (AS64500) is blocked");
    expect(refusalText({ reason: "no_country_database" })).toBe("the country database is not loaded");
    expect(refusalText({ reason: "login_required" })).toBeNull();
  });
});

describe("fixOf", () => {
  const limits = limitsOf({
    ip_allowlist: ["192.168.0.0/16"],
    ip_blocklist: ["203.0.113.7", "198.51.100.0/24"],
    allowed_countries: ["DE"],
    blocked_countries: ["FR", "RU"],
    blocked_asns: [64500, 3320]
  });

  it("changes only the list that refused", () => {
    expect(fixOf(refused("network_not_allowed"), limits)).toEqual({
      label: "Allow this address",
      change: { allowedIPs: ["192.168.0.0/16", "203.0.113.7"] }
    });
    expect(fixOf(refused("blocked_network"), limits)?.change).toEqual({ blockedIPs: ["198.51.100.0/24"] });
    expect(fixOf(refused("country_not_allowed"), limits)).toEqual({ label: "Allow France", change: { allowedCountries: ["DE", "FR"] } });
    expect(fixOf(refused("blocked_country"), limits)?.change).toEqual({ blockedCountries: ["RU"] });
    expect(fixOf(refused("blocked_operator"), limits)).toEqual({ label: "Allow Example Net", change: { blockedOperators: [3320] } });
  });

  it("never starts an allow list, that would shut out everyone else", () => {
    expect(fixOf(refused("network_not_allowed"), limitsOf())).toBeNull();
    expect(fixOf(refused("country_not_allowed"), limitsOf())).toBeNull();
  });

  it("offers nothing when the address is inside a larger blocked network or already allowed", () => {
    expect(fixOf({ ...refused("blocked_network"), ip: "198.51.100.4" }, limits)).toBeNull();
    expect(fixOf(refused("country_not_allowed"), limitsOf({ allowed_countries: ["DE", "FR"] }))).toBeNull();
    expect(fixOf(refused("crowdsec"), limits)).toBeNull();
  });
});

it("describes a place", () => {
  expect(placeText(visitor)).toBe("France, Example Net (AS64500)");
  expect(placeText({ asn: 3320 })).toBe("AS3320");
  expect(placeText({})).toBe("");
});

it("sends every list, also the empty ones", () => {
  expect(limitFields(limitsOf({ allowed_countries: ["DE"] }))).toEqual({
    ip_allowlist: [],
    ip_blocklist: [],
    allowed_countries: ["DE"],
    blocked_countries: [],
    blocked_asns: []
  });
  expect(sameLimits(limitsOf(), limitsOf({ blocked_asns: [] }))).toBe(true);
  expect(sameLimits(limitsOf(), limitsOf({ blocked_asns: [1] }))).toBe(false);
});
