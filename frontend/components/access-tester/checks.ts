import type { Tone } from "@/components/ui/status";
import { countryName } from "@/lib/countries";
import { formatDateTime } from "@/lib/format";

export interface ExplainStep {
  name: string;
  status: string;
  message: string;
}

export interface ExplainResponse {
  service_id: number;
  allowed: boolean;
  decision: string;
  steps: ExplainStep[];
}

export interface Asked {
  email: string;
  address: string;
}

export interface Check {
  label: string;
  tone: Tone;
  text: string;
}

const decisions: Record<string, string> = {
  deny_paused: "The service is paused.",
  deny_maintenance: "The service is under maintenance.",
  deny_not_deployed: "The service is not live yet.",
  deny_invalid_settings: "The settings of the service are not valid.",
  deny_blocklist: "The address is in the blocked networks.",
  deny_allowlist: "The address is not in the allowed networks.",
  deny_reputation: "The address is reported by CrowdSec.",
  deny_reputation_unavailable: "CrowdSec does not answer.",
  deny_country: "The country of the address is not allowed.",
  deny_operator: "The network operator of the address is blocked.",
  deny_country_unavailable: "The country database is not loaded.",
  deny_access_rule: "An access rule denies the request.",
  deny_devices_only: "Only connected devices may open the service.",
  deny_access_window: "The service is closed at this time.",
  deny_unauthenticated: "The service needs a login.",
  deny_inactive_user: "The user is deactivated.",
  deny_client_certificate: "The service needs a valid device certificate.",
  deny_service_key: "The key does not open the service.",
  deny_group_lookup: "The groups of the user could not be read.",
  deny_restricted_policy: "Neither the role nor a group of the user is allowed."
};

const labels: Record<string, string> = {
  service_deployed: "Service",
  settings: "Settings",
  service_enabled: "Paused",
  maintenance: "Maintenance",
  ip_blocklist: "Blocked networks",
  ip_allowlist: "Allowed networks",
  reputation: "CrowdSec",
  country: "Country",
  operator: "Network operator",
  access_rules: "Access rules",
  access_rules_lockdown: "Access rules",
  named_network: "Network",
  lockdown: "Lockdown",
  access_window: "Access hours",
  devices_only: "Devices",
  access_mode: "Login",
  client_certificate: "Device certificate",
  service_key: "Key",
  shared_link: "Shared link",
  user_resolved: "User",
  user_active: "Account",
  group_lookup: "Groups",
  restricted_policy: "Role and groups"
};

const certificateTexts: Record<string, string> = {
  "No client certificate is sent.": "None is sent",
  "The client certificate is not known.": "Not known",
  "The client certificate has expired.": "Expired",
  "The client certificate is revoked.": "Revoked",
  "The person of the client certificate is deactivated.": "Belongs to a deactivated person",
  "The client certificate belongs to nobody who is allowed.": "Belongs to nobody who is allowed"
};

const tones: Record<string, Tone> = { ok: "ok", fail: "bad" };

function plain(message: string) {
  return message.replace(/\s*\u2014\s*/g, ", ").replace(/;\s*/g, ", ");
}

function stepText({ name, status, message }: ExplainStep, asked: Asked) {
  const passed = status === "ok";
  switch (name) {
    case "service_deployed": {
      const deployed = /deployed at (\S+?)\.$/.exec(message)?.[1];
      return passed ? `Live since ${formatDateTime(deployed)}` : "Not live yet, no request is answered";
    }
    case "service_enabled":
      return "No request is answered";
    case "ip_blocklist":
      if (!asked.address) return "Not checked without an address";
      return passed ? "The address is not blocked" : "The address is blocked";
    case "ip_allowlist":
      if (!asked.address) return "Needs an address";
      return passed ? "The address is allowed" : "The address is not in the list";
    case "country":
    case "operator": {
      if (message.startsWith("Enter ")) return "Needs an address";
      if (message.startsWith("Local ")) return "Does not apply to local addresses";
      if (message.startsWith("No country")) return "The country database is not loaded";
      const value = /^(?:Country|Operator) (.+) is (?:not )?allowed\.$/.exec(message)?.[1] ?? "unknown";
      if (value === "unknown") return passed ? "Not known, allowed" : "Not known, refused";
      return `${name === "country" ? countryName(value) : value} is ${passed ? "allowed" : "not allowed"}`;
    }
    case "access_rules":
      if (message.startsWith("Enter ")) return "Needs an address";
      return message.startsWith("No access rule") ? "No rule matches" : plain(message).replace(/\.$/, "");
    case "lockdown":
      return "On, only people with an account get in";
    case "named_network":
      return message.replace(/^Client IP belongs to (.+)\.$/, "$1");
    case "access_rules_lockdown":
      return "Letting in without signing in does not count during a lockdown";
    case "access_window":
      return passed ? "Open at this time" : "Closed at this time";
    case "client_certificate":
      return certificateTexts[message] ?? message.replace(/^Client certificate (.+) is valid\.$/, "$1 is valid");
    case "service_key":
      return message.replace(/^Key (.+) is valid\.$/, "$1 is valid").replace(/\.$/, "");
    case "shared_link":
      if (passed) return "Lets the visitor in";
      return message.includes("SSH and VNC") ? "Does not open SSH and VNC" : "Does not work during a lockdown";
    case "access_mode":
      if (passed) return "Not needed, the service is public";
      return message.includes("restricted") ? "Needed, only for certain roles and groups" : "Needed, every user is allowed";
    case "user_resolved":
      if (passed) return /^User found: (\S+) \(role=(\w+)\)/.exec(message)?.slice(1).join(", ") ?? asked.email;
      return asked.email ? `No account with the address ${asked.email}` : "Nobody is signed in";
    case "user_active":
      return "Deactivated";
    case "restricted_policy":
      if (message.includes("matches an allowed role")) return "The role is allowed";
      if (message.includes("group allowed")) return "A group of the user is allowed";
      return passed ? "No restriction is set, every user is allowed" : "Neither the role nor a group is allowed";
    default:
      return plain(message);
  }
}

function checksFrom(response: ExplainResponse, asked: Asked): Check[] {
  return response.steps.map((step) => ({
    label: labels[step.name] ?? step.name.replace(/_/g, " ").replace(/^./, (first) => first.toUpperCase()),
    tone: tones[step.status] ?? "off",
    text: stepText(step, asked)
  }));
}

export function evaluate(response: ExplainResponse, asked: Asked) {
  const checks = checksFrom(response, asked);
  if (!response.allowed) {
    return { allowed: false, tone: "bad" as Tone, text: decisions[response.decision] ?? "The request is denied.", checks };
  }
  return { allowed: true, tone: "ok" as Tone, text: "The request reaches the service.", checks };
}
