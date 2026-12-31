import type { Tone } from "@/components/ui/status";
import { formatRelative, hasDate } from "@/lib/format";
import { hostMatches, serviceHostname } from "@/lib/service-host";
import type { Certificate, Service } from "@/lib/types";

const SOON = 14 * 24 * 60 * 60 * 1000;

export type CertificateState = "expired" | "failed" | "soon" | "waiting" | "valid";

const urgency: Record<CertificateState, number> = { expired: 0, failed: 0, soon: 1, waiting: 2, valid: 3 };

export const stateTone: Record<CertificateState, Tone> = {
  expired: "bad",
  failed: "bad",
  soon: "warn",
  waiting: "wait",
  valid: "ok"
};

export function certificateState(certificate: Certificate, now = Date.now()): CertificateState {
  const left = hasDate(certificate.expires_at) ? new Date(certificate.expires_at).getTime() - now : null;
  if (left !== null && left <= 0) return "expired";
  if (certificate.status === "failed") return "failed";
  if (left === null || certificate.status === "pending" || certificate.status === "renewing") return "waiting";
  return left < SOON ? "soon" : "valid";
}

const waitingText: Record<string, { text: string; short?: string }> = {
  name: { text: "Checking the name", short: "Checking" },
  reach: { text: "Checking port 80", short: "Checking" },
  order: { text: "Being issued" },
  wait: { text: "Waiting for DNS", short: "Waiting" }
};

/** What the list says about the expiry. `short` is for phones. */
export function expiryText(certificate: Certificate, now = Date.now()): { text: string; short?: string } {
  const relative = formatRelative(certificate.expires_at, "", now);
  switch (certificateState(certificate, now)) {
    case "expired":
      return { text: `Expired ${relative}${certificate.status === "failed" ? ", renewal failed" : ""}`, short: "Expired" };
    case "failed":
      return relative ? { text: `Renewal failed, expires ${relative}`, short: "Renewal failed" } : { text: "Not issued" };
    case "waiting":
      return waitingText[certificate.step] ?? { text: certificate.status === "renewing" ? "Renewing" : "Requested" };
    default:
      return { text: relative };
  }
}

export function byUrgency(now = Date.now()) {
  const time = (certificate: Certificate) => (hasDate(certificate.expires_at) ? new Date(certificate.expires_at).getTime() : 0);
  return (a: Certificate, b: Certificate) =>
    urgency[certificateState(a, now)] - urgency[certificateState(b, now)] || time(a) - time(b);
}

export function certificateTitle(certificate: Certificate) {
  return certificate.primary_domain || certificate.domain?.name || `Certificate ${certificate.id}`;
}

export function otherNames(certificate: Certificate) {
  return (certificate.sans ?? []).map((item) => item.domain_name);
}

function covers(certificate: Certificate, host: string) {
  return [certificateTitle(certificate), ...otherNames(certificate)].some((name) => name === host || hostMatches(name, host));
}

export function servicesUsing(certificate: Certificate, services: Service[]) {
  return services.filter((service) => covers(certificate, serviceHostname(service)));
}

/**
 * The certificate that matters for a domain and its subdomains. Each of the two
 * can have its own one, then the one with the more urgent state is returned.
 */
export function certificateFor(domain: string, certificates: Certificate[], now = Date.now()) {
  const order = byUrgency(now);
  const best = (host: string) => certificates.filter((item) => covers(item, host)).sort(order).at(-1);
  return [best(domain), best(`*.${domain}`)].filter((item) => item !== undefined).sort(order)[0];
}

export function issuerName(certificate: Certificate) {
  if (certificate.imported) return "Imported";
  return certificate.issuer === "letsencrypt_staging" ? "Let's Encrypt staging" : "Let's Encrypt";
}
