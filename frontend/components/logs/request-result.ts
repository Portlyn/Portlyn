import type { AccessLogEntry } from "@/lib/types";

export const outcomeOptions = [
  { value: "proxied", label: "Delivered" },
  { value: "denied", label: "Refused" },
  { value: "not_found", label: "No service" },
  { value: "degraded", label: "Service paused" }
];

const reasons: Record<string, string> = {
  login_required: "Sent to sign in",
  authz: "Refused, no access to this service",
  restricted_policy: "Refused, the user is not in an allowed group",
  network_policy: "Refused, address or country not allowed",
  access_rule_deny: "Refused by an access rule",
  access_window: "Refused, outside the allowed hours",
  non_canonical_path: "Refused, invalid path",
  ambiguous_path: "Refused, invalid path",
  bootstrap_admin_local_only: "Refused, first setup only works from the local network",
  route_miss: "No service for this address",
  session_bridge: "Signed in",
  route_access_bridge: "Access granted by PIN or code",
  magic_link: "Access granted by magic link"
};

function delivered(status: number) {
  if (status >= 502 && status <= 504) return "The service did not answer";
  if (status >= 500) return "Error in the service";
  if (status === 404) return "Not found by the service";
  if (status >= 400) return "Refused by the service";
  return "Delivered";
}

export function requestResult(entry: Pick<AccessLogEntry, "outcome" | "reason" | "status">) {
  if (entry.outcome === "degraded") return "Not sent, the service failed several times in a row";
  if (entry.outcome === "proxied") return delivered(entry.status);
  return reasons[entry.reason] ?? (entry.reason || entry.outcome).replaceAll("_", " ");
}
