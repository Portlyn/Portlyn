import { isWildcardHost, serviceHostname, serviceOrigin } from "@/lib/service-host";
import type { Service } from "@/lib/types";

export interface ServiceKey {
  id: number;
  service_id: number;
  name: string;
  prefix: string;
  status: "active" | "expired";
  paths: string[];
  methods: string[];
  in_address: boolean;
  last_used_at: string | null;
  expires_at: string | null;
  created_at: string;
}

export interface ServiceKeyCreated extends ServiceKey {
  key: string;
}

export interface ServiceKeyRequest {
  name: string;
  expires_in_days?: number;
  paths: string[];
  methods: string[];
  in_address: boolean;
}

/** WebDAV clients read with their own methods. */
export const readMethods = ["GET", "HEAD", "OPTIONS", "PROPFIND", "REPORT"];

export function keyScope({ methods, paths }: Pick<ServiceKey, "methods" | "paths">) {
  const may = methods.length === 0 ? "" : methods.every((method) => readMethods.includes(method)) ? "Only read" : methods.join(", ");
  const where = paths.length > 2 ? `${paths.length} paths` : paths.join(", ");
  return [may, where].filter(Boolean).join(", ") || "Everything";
}

/** Lines to copy, for a page that the key opens. */
export function keyExamples(service: Service, { key, paths, in_address }: Pick<ServiceKeyCreated, "key" | "paths" | "in_address">) {
  const host = serviceHostname(service);
  const path = paths.map((item) => item.replace(/\/\$$/, "")).find((item) => !item.includes("*")) ?? service.path;
  const url = `${serviceOrigin(isWildcardHost(host) ? host.replace(/^\*/, "app") : host)}${path || "/"}`;
  return {
    header: `X-Portlyn-Key: ${key}`,
    curl: `curl -H "X-Portlyn-Key: ${key}" "${url}"`,
    address: in_address ? `${url}?portlyn_key=${key}` : null
  };
}
