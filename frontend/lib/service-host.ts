import type { Service } from "@/lib/types";

export function buildServiceHostname(rootDomain?: string | null, subdomain?: string | null) {
  const root = (rootDomain || "").trim().toLowerCase();
  const prefix = (subdomain || "").trim().toLowerCase();
  if (!root) {
    return "";
  }
  if (!prefix) {
    return root;
  }
  return `${prefix}.${root}`;
}

export function isWildcardHost(host?: string | null) {
  return (host || "").trim().startsWith("*.");
}

export function hostMatches(pattern?: string | null, host?: string | null) {
  const expected = (pattern || "").trim().toLowerCase();
  const actual = (host || "").trim().toLowerCase();
  if (!expected || !actual) {
    return false;
  }
  if (!isWildcardHost(expected)) {
    return expected === actual;
  }
  const dot = actual.indexOf(".");
  if (dot <= 0 || actual.startsWith("*.")) {
    return false;
  }
  return `*${actual.slice(dot)}` === expected;
}

export function serviceHostname(service?: Partial<Service> | null) {
  if (!service) {
    return "";
  }
  return service.hostname || buildServiceHostname(service.domain?.name, service.subdomain);
}

/** Behind a port mapping the hub serves the dashboard and all services on the same port. */
export function serviceOrigin(host: string) {
  if (typeof window === "undefined") {
    return `https://${host}`;
  }
  const { protocol, port } = window.location;
  return `${protocol}//${host}${port ? `:${port}` : ""}`;
}

export function servicePublicURL(service?: Partial<Service> | null) {
  const host = serviceHostname(service);
  if (!host || isWildcardHost(host)) {
    return "";
  }
  const path = (service?.path || "/").trim();
  if (!path || path === "/") {
    return serviceOrigin(host);
  }
  return `${serviceOrigin(host)}${path.startsWith("/") ? path : `/${path}`}`;
}
