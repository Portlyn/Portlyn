import type { Service } from "@/lib/types";

export interface HeaderRule {
  name: string;
  value: string;
  remove: boolean;
  /** The value is a secret that the hub does not show. */
  hidden?: boolean;
}

export interface Maintenance {
  on: boolean;
  when_down: boolean;
  text: string;
  until: string | null;
  timezone: string;
  networks: string[];
}

export interface ServiceDelivery {
  maintenance: Maintenance;
  redirect: { keep_path: boolean; permanent: boolean } | null;
  request_headers: HeaderRule[];
  response_headers: HeaderRule[];
  security_headers: boolean;
  keep_path: boolean;
  answer_seconds: number;
  upload_mb: number;
  compress: boolean;
  http2: boolean;
}

export const standardDelivery: ServiceDelivery = {
  maintenance: { on: false, when_down: false, text: "", until: null, timezone: "", networks: [] },
  redirect: null,
  request_headers: [],
  response_headers: [],
  security_headers: false,
  keep_path: false,
  answer_seconds: 0,
  upload_mb: 0,
  compress: false,
  http2: false
};

export const deliveryOf = (service: Pick<Service, "delivery">): ServiceDelivery => ({ ...standardDelivery, ...service.delivery });

const FIXED = [
  "connection",
  "proxy-connection",
  "keep-alive",
  "proxy-authenticate",
  "proxy-authorization",
  "te",
  "trailer",
  "transfer-encoding",
  "upgrade",
  "content-length"
];

const plainName = (name: string) => name.trim().toLowerCase().replaceAll("_", "-");

export function headerProblem(rule: HeaderRule, others: HeaderRule[], forApp: boolean): { name?: string; value?: string } {
  const name = plainName(rule.name);
  if (!/^[!#$%&'*+.^_`|~0-9a-z-]+$/.test(name)) return { name: "A name such as X-Frame-Options" };
  if (name.startsWith("x-portlyn-") || FIXED.includes(name)) return { name: "Portlyn sets this one itself" };
  if (name === "host" && (!forApp || rule.remove)) return { name: "Can only be set for the app" };
  if (others.some((other) => plainName(other.name) === name)) return { name: "Already in the list" };
  if (rule.remove) return {};
  if (!rule.value.trim() && !rule.hidden) return { value: "Enter a value" };
  const unknown = rule.value.match(/\{[a-z_]+\}/g)?.find((part) => !["{host}", "{client_ip}", "{user_email}"].includes(part));
  return unknown ? { value: `${unknown} is unknown` } : {};
}

/** Empty means the standard, null that the text is not a number the hub accepts. */
export function wholeNumber(text: string, max: number): number | null {
  const value = text.trim() === "" ? 0 : Number(text);
  return Number.isInteger(value) && value >= 0 && value <= max ? value : null;
}

/** The address of a redirect. People type names without https:// in front. */
export function redirectTarget(text: string, ownHost: string, ownPath = "/"): { value: string } | { error: string } {
  const raw = text.trim();
  const error = "An address such as https://example.com";
  try {
    const url = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(raw) ? raw : `https://${raw}`);
    if (!raw || !/^https?:$/.test(url.protocol) || url.username || /\s/.test(raw)) return { error };
    const inside = `${url.pathname}/`.startsWith(`${ownPath.replace(/\/$/, "")}/`);
    if (url.host.toLowerCase() === ownHost.toLowerCase() && inside) return { error: "This is the address of the redirect itself" };
    return { value: url.pathname === "/" && !url.search && !url.hash ? url.origin : url.href };
  } catch {
    return { error };
  }
}

const two = (value: number) => String(value).padStart(2, "0");

/** The value of a datetime-local field, in the time of this browser. */
export function localInput(iso: string | null) {
  if (!iso) return "";
  const date = new Date(iso);
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}T${two(date.getHours())}:${two(date.getMinutes())}`;
}
