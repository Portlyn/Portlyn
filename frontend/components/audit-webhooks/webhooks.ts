import type { AuditWebhook } from "@/lib/types";

export const ALL_EVENTS = "*";

export const eventLabels: Record<string, string> = {
  [ALL_EVENTS]: "All events",
  login_succeeded: "Login",
  login_failed: "Failed login",
  mfa_verify_succeeded: "Second factor accepted",
  mfa_verify_failed: "Second factor rejected",
  break_glass_login: "Emergency login",
  magic_link_issued: "Login link created",
  passkey_registered: "Passkey added",
  passkey_deleted: "Passkey removed",
  route_pin_failed: "Wrong PIN",
  route_email_code_verify_failed: "Wrong email code",
  proxy_access: "Request to a service",
  create: "Something created",
  update: "Something changed",
  delete: "Something deleted",
  enroll: "Node added",
  node_heartbeat_rejected: "Node rejected",
  tunnel_bootstrap: "Tunnel set up",
  tunnel_revoke: "Tunnel removed",
  security_alert: "Security alert"
};

export const formatLabels: Record<AuditWebhook["format"], string> = {
  generic: "JSON",
  slack: "Slack",
  discord: "Discord",
  ntfy: "ntfy"
};

/** A webhook without events gets a fixed selection of important ones. */
export const DEFAULT_EVENTS = "Logins, changes and alerts";

export function eventSummary(events: string[]) {
  if (events.length === 0) return DEFAULT_EVENTS;
  if (events.includes(ALL_EVENTS)) return eventLabels[ALL_EVENTS];
  return events.length > 2 ? `${events.length} events` : events.map((event) => eventLabels[event] ?? event).join(", ");
}

/** "All events" and single events exclude each other, the latest choice wins. */
export function chooseEvents(before: string[], next: string[]) {
  if (!next.includes(ALL_EVENTS) || next.length === 1) return next;
  return before.includes(ALL_EVENTS) ? next.filter((event) => event !== ALL_EVENTS) : [ALL_EVENTS];
}

export function parseURL(value: string) {
  try {
    return new URL(value);
  } catch {
    return null;
  }
}
