import type { AccessRule } from "@/lib/types";
import rules from "./app-rules.json";

type App = keyof typeof rules;

const letters = (text: string) => text.toLowerCase().replace(/[^a-z0-9]/g, "");

/** The app behind a service, when its mobile apps are known. The name says more than the address, and the domain says nothing. */
export function appWithRules(name: string, host = ""): App | null {
  const apps = Object.keys(rules) as App[];
  const named = (hint: string) => apps.find((app) => letters(hint).includes(letters(app)));
  return named(name) ?? named(host.split(".")[0]) ?? null;
}

/** Opens what the mobile app calls. The rule for admins has to come first, it lies inside of the open paths. */
export function rulesForApp(app: App, basePath = "/"): AccessRule[] {
  const base = basePath.trim().replace(/\/+$/, "");
  const below = (paths: string[]) => paths.map((path) => `${base}${path}`);
  return [
    { name: `${app} for admins`, action: "authenticate", sources: [], paths: below(rules[app].admin) },
    { name: `${app} app`, action: "allow", sources: [], paths: below(rules[app].open) }
  ];
}

export function letsAppIn(existing: AccessRule[], app: App, basePath = "/") {
  const [, open] = rulesForApp(app, basePath);
  return existing.some((rule) => rule.action === "allow" && rule.sources.length === 0 && (rule.paths.length === 0 || open.paths.some((path) => rule.paths.includes(path))));
}
