import { hasDate } from "@/lib/format";
import type { SessionInfo, User } from "@/lib/types";

export function displayName(user: User) {
  return user.display_name || user.email;
}

export function roleLabel(user: User) {
  return user.role === "admin" ? "Admin" : "Viewer";
}

export function signInLabel(user: User) {
  const providers = user.sign_in_providers ?? [];
  const names = user.auth_provider === "oidc" ? providers : ["Password", ...providers];
  return names.join(", ") || "Nothing, the provider is gone";
}

const browsers: Array<[RegExp, string]> = [
  [/Edg\w*\//, "Edge"],
  [/OPR\//, "Opera"],
  [/Firefox\/|FxiOS\//, "Firefox"],
  [/Chrome\/|CriOS\//, "Chrome"],
  [/Safari\//, "Safari"]
];

const systems: Array<[RegExp, string]> = [
  [/iPhone/, "iPhone"],
  [/iPad/, "iPad"],
  [/Android/, "Android"],
  [/Windows/, "Windows"],
  [/Mac OS X/, "macOS"],
  [/CrOS/, "ChromeOS"],
  [/Linux/, "Linux"]
];

export function describeAgent(agent: string) {
  const browser = browsers.find(([pattern]) => pattern.test(agent))?.[1];
  const system = systems.find(([pattern]) => pattern.test(agent))?.[1];
  return [browser ?? system, browser && system].filter(Boolean).join(" on ") || agent.split("/")[0] || "Unknown browser";
}

export function sessionState(session: SessionInfo, now = Date.now()): "active" | "revoked" | "expired" {
  if (hasDate(session.revoked_at)) {
    return "revoked";
  }
  return new Date(session.expires_at).getTime() > now ? "active" : "expired";
}
