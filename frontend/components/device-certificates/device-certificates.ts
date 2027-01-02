import { effectiveSource, whoOf } from "@/lib/service-access";
import type { AccessLogEntry, Service } from "@/lib/types";

export const CERTIFICATES = "/api/v1/client-certificates";
export const AUTHORITIES = "/api/v1/client-authorities";

export interface DeviceCertificate {
  id: number;
  name: string;
  status: "active" | "expired" | "revoked";
  authority_id: number;
  authority_name?: string;
  user_id: number | null;
  user_email?: string;
  expires_at: string;
  last_used_at: string | null;
}

export interface NewDeviceCertificate extends DeviceCertificate {
  password: string;
  /** Base64 */
  file: string;
  file_url: string;
}

export interface Authority {
  id: number;
  name: string;
  certificate_pem: string;
  uploaded: boolean;
  can_sign: boolean;
  expires_at: string;
}

export function asksForCertificate(service: Service) {
  const source = effectiveSource(service);
  const who = whoOf(source);
  return who === "certificate" || (who !== "public" && Boolean(source.config?.client_cert));
}

/** A proxy that names the visitor has ended the encryption, and with it the certificate. */
export function throughProxy(entries: AccessLogEntry[]) {
  return entries.some(
    (entry) => entry.reason === "client_cert_behind_proxy" || Boolean(entry.peer_addr && entry.peer_addr !== entry.remote_addr)
  );
}

/** A phone cannot open an address that only works on the computer of the admin. */
export function phoneLink(url: string) {
  const host = URL.parse(url)?.hostname ?? "";
  return !host || host === "localhost" || host === "[::1]" || host.startsWith("127.") ? null : url;
}

export function fileFrom(base64: string) {
  return new Blob([Uint8Array.from(atob(base64), (letter) => letter.charCodeAt(0))], { type: "application/x-pkcs12" });
}
