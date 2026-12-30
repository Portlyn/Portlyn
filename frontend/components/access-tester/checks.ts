import type { Tone } from "@/components/ui/status";
import { formatDateTime } from "@/lib/format";
import type { Service } from "@/lib/types";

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
  deny_not_deployed: "The service is not live yet.",
  deny_blocklist: "The address is in the blocked networks.",
  deny_allowlist: "The address is not in the allowed networks.",
  deny_access_rule: "An access rule denies the request.",
  deny_access_window: "The service is closed at this time.",
  deny_unauthenticated: "The service needs a login.",
  deny_inactive_user: "The user is deactivated.",
  deny_group_lookup: "The groups of the user could not be read.",
  deny_restricted_policy: "Neither the role nor a group of the user is allowed."
};

const labels: Record<string, string> = {
  service_deployed: "Service",
  ip_blocklist: "Blocked networks",
  ip_allowlist: "Allowed networks",
  access_rules: "Access rules",
  access_window: "Access hours",
  access_mode: "Login",
  user_resolved: "User",
  user_active: "Account",
  group_lookup: "Groups",
  restricted_policy: "Role and groups"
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
    case "ip_blocklist":
      if (!asked.address) return "Not checked without an address";
      return passed ? "The address is not blocked" : "The address is blocked";
    case "ip_allowlist":
      if (!asked.address) return "Needs an address";
      return passed ? "The address is allowed" : "The address is not in the list";
    case "access_rules":
      if (message.startsWith("Enter ")) return "Needs an address";
      return message.startsWith("No access rule") ? "No rule matches" : plain(message).replace(/\.$/, "");
    case "access_window":
      return passed ? "Open at this time" : "Closed at this time";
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

/** Limits that the hub enforces but leaves out of its explanation. */
function untested(service: Service): string[] {
  const countries = service.allowed_countries.length + service.blocked_countries.length > 0;
  const networks = (service.domain?.ip_allowlist.length ?? 0) + (service.domain?.ip_blocklist.length ?? 0) > 0;
  return [
    countries && "Countries",
    networks && `Networks of ${service.domain?.name}`,
    service.use_group_policy && "Rules of the service group"
  ].filter((label): label is string => Boolean(label));
}

export function evaluate(service: Service, response: ExplainResponse, asked: Asked) {
  const missing = untested(service);
  const checks = [
    ...checksFrom(response, asked),
    ...missing.map((label): Check => ({ label, tone: "wait", text: "Not part of this test" }))
  ];
  if (!service.enabled) {
    checks.unshift({ label: "Paused", tone: "bad", text: "No request is answered" });
    return { allowed: false, tone: "bad" as Tone, text: "The service is paused.", checks };
  }
  if (!response.allowed) {
    return { allowed: false, tone: "bad" as Tone, text: decisions[response.decision] ?? "The request is denied.", checks };
  }
  return missing.length > 0
    ? { allowed: true, tone: "warn" as Tone, text: "Unless one of the untested limits applies.", checks }
    : { allowed: true, tone: "ok" as Tone, text: "The request reaches the service.", checks };
}
