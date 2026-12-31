import type { AuditWebhook } from "@/lib/types";

const ALL_EVENTS = "*";

export const eventLabels: Record<string, string> = {
  service_down: "Service stopped answering",
  service_up: "Service answers again",
  node_down: "Node went offline",
  node_up: "Node is back",
  certificate_failed: "Certificate not renewed",
  certificate_recovered: "Certificate valid again",
  update_available: "New version of Portlyn",
  backup_failed: "Backup failed",
  backup_recovered: "Backup works again",
  traffic_limit_near: "Monthly traffic limit is close",
  traffic_limit_reached: "Monthly traffic limit reached",
  lockdown_started: "Lockdown started",
  lockdown_ended: "Lockdown ended",
  target_down: "Service moved to another target",
  target_up: "Target answers again",
  login_succeeded: "Sign-in",
  login_failed: "Failed sign-in",
  break_glass_login_succeeded: "Emergency sign-in",
  break_glass_login_failed: "Failed emergency sign-in",
  magic_link_issued: "Link shared",
  terminal_session_started: "SSH or VNC session started",
  terminal_session_ended: "SSH or VNC session ended",
  passkey_registered: "Passkey added",
  passkey_deleted: "Passkey removed",
  route_pin_failed: "Wrong PIN",
  route_email_code_verify_failed: "Wrong email code",
  proxy_access: "Visitor refused",
  create: "Something created",
  update: "Something changed",
  delete: "Something deleted",
  enroll: "Node added",
  node_heartbeat_rejected: "Node rejected",
  tunnel_revoke: "Tunnel removed"
};

export const formatLabels: Record<AuditWebhook["format"], string> = {
  generic: "JSON",
  slack: "Slack",
  discord: "Discord",
  ntfy: "ntfy"
};

const outages = Object.keys(eventLabels).slice(0, 11);

export type Topic = "outages" | "usual" | "all" | "own";

export const topicLabels: Record<Topic, string> = {
  outages: "Outages",
  usual: "Outages, sign-ins and changes",
  all: "Everything",
  own: "Choose"
};

const same = (a: string[], b: string[]) => a.length === b.length && a.every((event) => b.includes(event));

/** A webhook without events gets a fixed selection from the hub. */
export function topicOf(events: string[]): Topic {
  if (events.length === 0) return "usual";
  if (events.includes(ALL_EVENTS)) return "all";
  return same(events, outages) ? "outages" : "own";
}

export function eventsOf(topic: Topic, own: string[]) {
  if (topic === "usual") return [];
  if (topic === "all") return [ALL_EVENTS];
  return topic === "outages" ? outages : own;
}

export function eventSummary(events: string[]) {
  const topic = topicOf(events);
  if (topic !== "own") return topicLabels[topic];
  return events.length > 2 ? `${events.length} events` : events.map((event) => eventLabels[event] ?? event).join(", ");
}

export function parseURL(value: string) {
  try {
    return new URL(value);
  } catch {
    return null;
  }
}
