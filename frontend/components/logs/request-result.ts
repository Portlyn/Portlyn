import { type Place, refusalText } from "@/lib/limits";
import type { AccessLogEntry } from "@/lib/types";

export const outcomeOptions = [
  { value: "proxied", label: "Delivered" },
  { value: "refused", label: "Refused" },
  { value: "sign_in", label: "Sent to sign in" },
  { value: "not_found", label: "No service" },
  { value: "degraded", label: "Target down" },
  { value: "closed", label: "Paused or maintenance" }
];

/** What let the visitor in. */
export const ways: Record<string, string> = {
  public: "Open to anyone",
  rule: "Access rule",
  certificate: "Device certificate",
  key: "Key",
  link: "Shared link",
  pin: "PIN",
  email_code: "Code by email",
  account: "Account",
  device: "Device in the tunnel"
};

const reasons: Record<string, string> = {
  login_required: "Sent to sign in",
  paused: "Not sent, the service is paused",
  maintenance: "Shown the maintenance page",
  authz: "Refused, no access to this service",
  restricted_policy: "Refused, the user is not among those let in",
  /** Entries from 1.7 and older do not say which. */
  network_policy: "Refused, address or country not allowed",
  access_rule_deny: "Refused by an access rule",
  access_window: "Refused, outside the allowed hours",
  devices_only: "Refused, only open to connected devices",
  non_canonical_path: "Refused, invalid path",
  ambiguous_path: "Refused, invalid path",
  bootstrap_admin_local_only: "Refused, first setup only works from the local network",
  client_cert_missing: "Refused, no device certificate",
  client_cert_unknown: "Refused, unknown device certificate",
  client_cert_expired: "Refused, the device certificate has expired",
  client_cert_revoked: "Refused, the device certificate is revoked",
  client_cert_inactive_user: "Refused, the person of the device certificate is deactivated",
  client_cert_behind_proxy: "Refused, a proxy in front keeps device certificates away",
  misdirected: "Sent to a new connection",
  route_miss: "No service for this address",
  session_bridge: "Signed in",
  route_access_bridge: "Access granted by PIN or code",
  magic_link: "Opened with a shared link",
  service_key: "Opened with a key in the address",
  lockdown: "Refused during a lockdown",
  invalid_configuration: "Refused, the settings of the service are not valid",
  invalid_key: "Refused, wrong key",
  expired_key: "Refused, the key has ended",
  key_unchecked: "The key could not be checked",
  key_scope: "Refused, the key is not for this path or method",
  key_in_address: "Refused, the key may not be in the address",
  too_many_wrong_keys: "Refused, too many wrong keys",
  target_asleep: "Waiting for a sleeping machine"
};

function delivered(status: number) {
  if (status === 413) return "Refused, the upload is too large";
  if (status >= 502 && status <= 504) return "The service did not answer";
  if (status >= 500) return "Error in the service";
  if (status === 404) return "Not found by the service";
  if (status >= 400) return "Refused by the service";
  return "Delivered";
}

export function requestResult(entry: Pick<AccessLogEntry, "outcome" | "reason" | "status" | "country" | "asn" | "operator">) {
  if (entry.outcome === "degraded") return "Not sent, the service failed several times in a row";
  if (entry.outcome === "proxied") return delivered(entry.status);
  const limit = refusalText(entry);
  if (limit) return `Refused, ${limit}`;
  return reasons[entry.reason] ?? (entry.reason || entry.outcome).replaceAll("_", " ");
}

/** The same for the details of an audit entry. */
export function resultOfDetails(details: Record<string, unknown>, status = 0) {
  const text = (name: string) => (typeof details[name] === "string" ? details[name] : "");
  return requestResult({ outcome: text("outcome"), reason: text("reason"), status, ...placeOfDetails(details) });
}

export function placeOfDetails({ country, asn, operator }: Record<string, unknown>): Place {
  return {
    country: typeof country === "string" ? country : undefined,
    asn: typeof asn === "number" ? asn : undefined,
    operator: typeof operator === "string" ? operator : undefined
  };
}
