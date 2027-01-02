import { type LineTone, statusTone } from "@/components/logs/format";
import { resultOfDetails } from "@/components/logs/request-result";
import type { AuditLog } from "@/lib/types";

interface Resource {
  label: string;
  /** Page of a single entry, the ID is added at the end. */
  detail?: string;
  list?: string;
}

export const resources: Record<string, Resource> = {
  service: { label: "service", detail: "/services/detail?id=" },
  service_group: { label: "service group", list: "/service-groups" },
  port_forward: { label: "port", list: "/ports" },
  domain: { label: "domain", list: "/domains" },
  certificate: { label: "certificate", list: "/certificates" },
  dns_provider: { label: "DNS provider", list: "/dns-providers" },
  node: { label: "node", list: "/nodes" },
  node_enrollment_token: { label: "node setup token", list: "/nodes" },
  client: { label: "device", list: "/clients" },
  user: { label: "user", detail: "/users/detail?id=" },
  group: { label: "group", detail: "/groups/detail?id=" },
  auth: { label: "sign-in" },
  session: { label: "session" },
  user_credential: { label: "passkey" },
  client_certificate: { label: "device certificate", list: "/device-certificates" },
  client_authority: { label: "certificate authority", list: "/device-certificates" },
  api_token: { label: "API token", list: "/api-tokens" },
  audit_webhook: { label: "webhook", list: "/audit-webhooks" },
  update: { label: "update", list: "/system" },
  app_settings: { label: "settings", list: "/settings" },
  network_settings: { label: "network protection", list: "/settings?area=network" },
  request_log: { label: "request log", list: "/settings?area=requests" },
  traffic: { label: "traffic", list: "/traffic" },
  tunnel_settings: { label: "tunnel settings", list: "/settings?area=tunnel" },
  security: { label: "encryption key" },
  named_network: { label: "network", list: "/networks" },
  lockdown: { label: "lockdown", list: "/overview" },
  proxy_request: { label: "request" }
};

export const resourceOptions = Object.entries(resources).map(([value, { label }]) => ({
  value,
  label: label.charAt(0).toUpperCase() + label.slice(1)
}));

/** Actions that say everything without the kind of resource. */
const events: Record<string, string> = {
  login_succeeded: "Signed in",
  login_failed: "Sign-in failed",
  sso_login_succeeded: "Signed in with SSO",
  sso_login_failed: "SSO sign-in failed",
  otp_login_succeeded: "Signed in with email code",
  otp_login_failed: "Email code rejected",
  otp_requested: "Email code requested",
  otp_request_failed: "Email code request failed",
  setup_completed: "Set up this hub",
  backup_restored: "Restored a backup",
  rescue_link_created: "Created a rescue link on the server",
  rescue_succeeded: "Signed in with a rescue link",
  rescue_failed: "Rescue link rejected",
  break_glass_login_succeeded: "Emergency sign-in",
  break_glass_login_failed: "Emergency sign-in failed",
  proxy_access: "Request refused",
  route_pin_succeeded: "PIN accepted",
  route_pin_failed: "Wrong PIN",
  route_email_code_requested: "Access code requested",
  route_email_code_request_failed: "Access code request failed",
  route_email_code_verified: "Access code accepted",
  route_email_code_verify_failed: "Access code rejected",
  magic_link_issued: "Shared a link",
  shared_link_ended: "Ended shared link",
  visit_ended: "Ended visit",
  service_key_created: "Created key for apps",
  service_key_revoked: "Revoked key for apps",
  terminal_session_started: "Connected with SSH or VNC",
  terminal_session_ended: "SSH or VNC session ended",
  terminal_session_refused: "SSH or VNC connection failed",
  host_key_confirmed: "Confirmed the key of a machine",
  host_key_forgotten: "Forgot the key of a machine",
  end: "Ended a session",
  password_changed: "Changed password",
  mfa_setup_started: "Started two-factor setup",
  mfa_enabled: "Turned on two-factor",
  mfa_disabled: "Turned off two-factor",
  mfa_recovery_regenerated: "Created new recovery codes",
  mfa_reset: "Reset two-factor",
  passkey_registered: "Added passkey",
  passkey_deleted: "Deleted passkey",
  session_revoked: "Ended session",
  session_revoke_all: "Ended all sessions",
  account_setup_completed: "Finished account setup",
  bootstrap_dismissed: "Skipped first setup",
  role_change: "Changed role",
  security_rotation_reencrypt_data_key: "Replaced encryption key",
  test_email: "Sent test email",
  backup_download: "Downloaded backup",
  lockdown_started: "Started lockdown",
  lockdown_ended: "Ended lockdown",
  enroll: "Node connected for the first time",
  node_heartbeat_accepted: "Node is online",
  node_heartbeat_rejected: "Node heartbeat rejected",
  tunnel_self_bootstrap: "Node set up its tunnel",
  tunnel_revoke: "Revoked tunnel",
  certificate_status_changed: "Certificate status changed",
  certificate_failed: "Certificate not renewed",
  certificate_recovered: "Certificate valid again",
  service_down: "Service stopped answering",
  service_up: "Service answers again",
  target_down: "Service moved to another target",
  target_up: "Target answers again",
  node_down: "Node went offline",
  node_up: "Node is back",
  update_available: "New version available",
  backup_failed: "Backup failed",
  backup_recovered: "Backup works again",
  traffic_limit_near: "Monthly traffic limit is close",
  traffic_limit_reached: "Monthly traffic limit reached",
  request_log_export: "Exported requests",
  block_address: "Blocked address",
  unblock_address: "Unblocked address",
  import_pem: "Imported certificate",
  country_database_uploaded: "Uploaded country database",
  country_database_automatic: "Turned on automatic country database"
};

const verbs: Record<string, string> = {
  create: "Created",
  auto_create: "Automatically created",
  update: "Updated",
  upsert: "Saved",
  delete: "Deleted",
  revoke: "Revoked",
  renew: "Renewed",
  retry: "Retried",
  rotate: "Replaced key of",
  rotate_secret: "Replaced secret of",
  redeploy: "Redeployed",
  wake: "Woke the machine of",
  test: "Tested",
  sync_status: "Checked",
  activate: "Activated",
  deactivate: "Deactivated",
  membership_add: "Added member to",
  membership_remove: "Removed member from"
};

type AuditDetails = Record<string, unknown>;

export function parseDetails(raw?: string | null): AuditDetails | string | null {
  if (!raw) return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) return parsed as AuditDetails;
    return parsed === null ? null : raw;
  } catch {
    return raw;
  }
}

function text(details: AuditDetails | string | null, ...keys: string[]) {
  if (!details || typeof details === "string") return "";
  for (const key of keys) {
    const value = details[key];
    if (typeof value === "string" && value) return value;
  }
  return "";
}

/** Current names by resource type. A type that is missing here was not looked up. */
export type AuditNames = Record<string, Map<number, string> | undefined>;

export function describeAction(item: AuditLog) {
  if (events[item.action]) return events[item.action];
  const kind = resources[item.resource_type]?.label ?? item.resource_type.replaceAll("_", " ");
  if (verbs[item.action]) return `${verbs[item.action]} ${kind}`;
  const words = item.action.replaceAll("_", " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** The name of what was changed, or its number when the name is no longer known. */
export function describeSubject(item: AuditLog, names: AuditNames) {
  const details = parseDetails(item.details);
  if (item.action === "proxy_access") return `${item.host ?? ""}${item.path ?? ""}`;
  const known =
    text(details, "name", "primary_domain", "label") ||
    names[item.resource_type]?.get(item.resource_id ?? 0) ||
    (item.resource_type === "user" && text(details, "email"));
  if (known) return known;
  if (item.resource_type === "auth" || item.resource_type === "app_settings") return "";
  return item.resource_id ? `#${item.resource_id}` : "";
}

export function describeActor(item: AuditLog, names: AuditNames) {
  if (item.user_id) return names.user?.get(item.user_id) ?? `Deleted user ${item.user_id}`;
  if (item.action === "service_down" || item.action === "service_up") return "System";
  const visitor = item.resource_type === "service" || item.resource_type === "proxy_request";
  return text(parseDetails(item.details), "email", "source") || (visitor ? "Visitor" : "System");
}

export function describeResult(item: AuditLog) {
  const details = parseDetails(item.details);
  if (!details || typeof details === "string" || !text(details, "outcome")) return item.status_code ? String(item.status_code) : "";
  const result = resultOfDetails(details, item.status_code);
  return item.status_code ? `${result} (${item.status_code})` : result;
}

export function resourceLink(item: AuditLog, names: AuditNames) {
  const resource = resources[item.resource_type];
  if (!resource) return null;
  if (resource.list) return resource.list;
  if (!resource.detail || !item.resource_id || item.action === "delete") return null;
  if (names[item.resource_type]?.has(item.resource_id) === false) return null;
  return `${resource.detail}${item.resource_id}`;
}

export function auditTone(item: AuditLog): LineTone {
  if (statusTone(item.status_code) === "bad") return "bad";
  return /_(failed|rejected)$/.test(item.action) || statusTone(item.status_code) ? "warn" : undefined;
}
