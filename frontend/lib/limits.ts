import { countryName } from "@/lib/countries";

/** Who may reach a service or a port, by address. */
export interface Limits {
  allowedIPs: string[];
  blockedIPs: string[];
  allowedCountries: string[];
  blockedCountries: string[];
  /** Numbers of network operators. */
  blockedOperators: number[];
}

export interface LimitFields {
  ip_allowlist: string[];
  ip_blocklist: string[];
  allowed_countries: string[];
  blocked_countries: string[];
  blocked_asns: number[];
}

export function limitsOf(item?: Partial<LimitFields> | null): Limits {
  return {
    allowedIPs: item?.ip_allowlist ?? [],
    blockedIPs: item?.ip_blocklist ?? [],
    allowedCountries: item?.allowed_countries ?? [],
    blockedCountries: item?.blocked_countries ?? [],
    blockedOperators: item?.blocked_asns ?? []
  };
}

export function limitFields(limits: Limits): LimitFields {
  return {
    ip_allowlist: limits.allowedIPs,
    ip_blocklist: limits.blockedIPs,
    allowed_countries: limits.allowedCountries,
    blocked_countries: limits.blockedCountries,
    blocked_asns: limits.blockedOperators
  };
}

/** Only the lists that differ, so that a change elsewhere is not overwritten. */
export function changedFields(before: Limits, after: Limits): Partial<LimitFields> {
  const old = Object.entries(limitFields(before)).map(([key, value]) => `${key} ${JSON.stringify(value)}`);
  return Object.fromEntries(Object.entries(limitFields(after)).filter(([key, value]) => !old.includes(`${key} ${JSON.stringify(value)}`)));
}

export function sameLimits(a: Limits, b: Limits) {
  return Object.keys(changedFields(a, b)).length === 0;
}

export function hasPlaceRules(limits: Limits) {
  return limits.allowedCountries.length + limits.blockedCountries.length + limits.blockedOperators.length > 0;
}

export interface Place {
  country?: string;
  asn?: number;
  operator?: string;
}

export function operatorName(asn: number, name?: string) {
  return name ? `${name} (AS${asn})` : `AS${asn}`;
}

/** For example "Germany, Deutsche Telekom AG (AS3320)". */
export function placeText({ country, asn, operator }: Place) {
  return [country && countryName(country), asn && operatorName(asn, operator)].filter(Boolean).join(", ");
}

export interface Refusal extends Place {
  reason: string;
  ip: string;
}

/** Says which limit refused an address, or nothing for other reasons. */
export function refusalText({ reason, country, asn, operator }: Omit<Refusal, "ip">) {
  const land = country ? countryName(country) : "the country";
  switch (reason) {
    case "blocked_network":
      return "the address is in the blocked networks";
    case "network_not_allowed":
      return "the address is not in the allowed networks";
    case "country_not_allowed":
      return `${land} is not in the allowed countries`;
    case "blocked_country":
      return `${land} is blocked`;
    case "country_unknown":
      return "the country of the address is not known";
    case "blocked_operator":
      return `${asn ? operatorName(asn, operator) : "the network operator"} is blocked`;
    case "crowdsec":
      return "the address is reported by CrowdSec";
    case "crowdsec_unavailable":
      return "CrowdSec does not answer";
    case "no_country_database":
      return "the country database is not loaded";
    default:
      return null;
  }
}

export interface Fix {
  label: string;
  change: Partial<Limits>;
}

const without = <T,>(items: T[], gone: T) => items.filter((item) => item !== gone);

/**
 * The smallest change that lets the visitor in. Nothing when the lists no
 * longer refuse or when a larger network would have to be taken apart.
 */
export function fixOf({ reason, ip, country, asn, operator }: Refusal, limits: Limits): Fix | null {
  const land = country ? countryName(country) : "";
  const client = `Allow this ${ip.includes("/") ? "network" : "address"}`;
  switch (reason) {
    case "network_not_allowed":
      if (!ip || limits.allowedIPs.length === 0 || limits.allowedIPs.includes(ip)) return null;
      return { label: client, change: { allowedIPs: [...limits.allowedIPs, ip] } };
    case "blocked_network":
      if (!limits.blockedIPs.includes(ip)) return null;
      return { label: client, change: { blockedIPs: without(limits.blockedIPs, ip) } };
    case "country_not_allowed":
      if (!country || limits.allowedCountries.length === 0 || limits.allowedCountries.includes(country)) return null;
      return { label: `Allow ${land}`, change: { allowedCountries: [...limits.allowedCountries, country] } };
    case "blocked_country":
      if (!country || !limits.blockedCountries.includes(country)) return null;
      return { label: `Allow ${land}`, change: { blockedCountries: without(limits.blockedCountries, country) } };
    case "blocked_operator":
      if (!asn || !limits.blockedOperators.includes(asn)) return null;
      return { label: `Allow ${operator || operatorName(asn)}`, change: { blockedOperators: without(limits.blockedOperators, asn) } };
    default:
      return null;
  }
}
