import type { Certificate, DomainDNS } from "@/lib/types";
import { certificateState } from "./certificate-state";

export interface ProgressStep {
  label: string;
  state: "ok" | "bad" | "wait" | "off";
}

const overHTTP = [
  ["Name points here", "Name does not point here"],
  ["Reachable on port 80", "Not reachable on port 80"],
  ["Certificate issued", "Certificate not issued"]
];
const overDNS = [
  ["DNS record created", "DNS record not created"],
  ["Certificate issued", "Certificate not issued"]
];

const failedAt: Record<string, number> = {
  no_record: 0,
  points_elsewhere: 0,
  private_address: 0,
  address_unknown: 0,
  not_reachable: 1
};

function currentStep(certificate: Certificate) {
  const viaDNS = certificate.challenge_type === "dns-01";
  if (certificateState(certificate) !== "waiting") {
    if (viaDNS) return certificate.failure_code.startsWith("provider_") ? 0 : 1;
    return failedAt[certificate.failure_code] ?? 2;
  }
  if (viaDNS) return certificate.step === "wait" ? 1 : 0;
  return certificate.step === "order" ? 2 : certificate.step === "reach" ? 1 : 0;
}

/** The way to a certificate, or nothing when it is there or came from a file. */
export function progressOf(certificate: Certificate): ProgressStep[] {
  const waiting = certificateState(certificate) === "waiting";
  if (certificate.imported || (!waiting && certificate.status !== "failed")) return [];
  const current = currentStep(certificate);
  return (certificate.challenge_type === "dns-01" ? overDNS : overHTTP).map(([label, failed], index) => {
    const state = index < current ? "ok" : index > current ? "off" : waiting ? "wait" : "bad";
    return { label: state === "bad" ? failed : label, state };
  });
}

const titles: Record<string, string> = {
  no_record: "The DNS record is missing",
  points_elsewhere: "The name leads to another server",
  private_address: "The name leads into a local network",
  address_unknown: "The address of this server is not known",
  not_reachable: "Port 80 cannot be reached from the internet",
  provider_missing: "A DNS provider is needed",
  provider_refused: "The DNS provider refused",
  provider_unreachable: "The DNS provider does not answer",
  not_propagated: "The DNS record did not show up",
  rate_limited: "Let's Encrypt has reached a limit",
  caa: "The domain does not allow Let's Encrypt",
  name_refused: "Let's Encrypt refuses this name",
  email_refused: "Let's Encrypt refuses the email address",
  issuer_unreachable: "Let's Encrypt does not answer",
  acme_off: "Automatic certificates are turned off"
};

export function failureTitle(certificate: Certificate) {
  return titles[certificate.failure_code] ?? "The certificate could not be issued";
}

export type Fix =
  | { kind: "records"; label: string; domainID: number; names: string[]; replace: boolean }
  | { kind: "own-address"; label: string; name: string }
  | { kind: "use-dns"; label: string; providerID: number }
  | { kind: "link"; label: string; href: string };

const nameOf = (certificate: Certificate) => certificate.primary_domain || certificate.domain?.name || "";

/** The one button that removes the cause, if there is one. */
export function fixFor(certificate: Certificate, domains: DomainDNS[]): Fix | null {
  const dns = domains.find((item) => item.domain_id === certificate.domain_id);
  const provider = dns?.dns_provider_id ?? null;
  const connect: Fix = provider
    ? { kind: "use-dns", label: "Use DNS instead", providerID: provider }
    : { kind: "link", label: "Add a DNS provider", href: `/dns-providers?new=${dns?.suggested_provider_type ?? ""}` };
  const missing = [nameOf(certificate), ...(certificate.sans ?? []).map((item) => item.domain_name)];

  switch (certificate.failure_code) {
    case "no_record":
    case "points_elsewhere":
      if (dns?.creates_records && dns.records.length > 0) {
        const replace = certificate.failure_code === "points_elsewhere";
        return { kind: "records", label: replace ? "Point it here" : "Create the record", domainID: dns.domain_id, names: missing, replace };
      }
      return { kind: "link", label: "Show the record", href: `/domains?id=${certificate.domain_id}` };
    case "address_unknown":
      return { kind: "own-address", label: "Yes, this server", name: nameOf(certificate) };
    case "private_address":
    case "not_reachable":
    case "provider_missing":
      return connect;
    case "provider_refused":
    case "provider_unreachable":
      return { kind: "link", label: "Open DNS provider", href: `/dns-providers?id=${certificate.dns_provider_id ?? ""}` };
    case "email_refused":
      return { kind: "link", label: "Change the email", href: "/settings?area=https" };
    default:
      return null;
  }
}
