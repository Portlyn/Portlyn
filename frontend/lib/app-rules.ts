import type { AccessRule } from "@/lib/types";
import apps from "./app-rules.json";

type App = keyof typeof apps;

/** `changes` are calls for admins on paths that the app needs for reading. */
interface AppPaths {
  admin: string[];
  changes?: { methods: string[]; paths: string[] }[];
  open: string[];
}

const rules: Record<App, AppPaths> = apps;

const letters = (text: string) => text.toLowerCase().replace(/[^a-z0-9]/g, "");

/** The app behind a service, when its mobile apps are known. The name says more than the address, and the domain says nothing. */
export function appWithRules(name: string, host = ""): App | null {
  const apps = Object.keys(rules) as App[];
  const named = (hint: string) => apps.find((app) => letters(hint).includes(letters(app)));
  return named(name) ?? named(host.split(".")[0]) ?? null;
}

/** Opens what the mobile app calls. The rules for admins have to come first, they lie inside of the open paths. */
export function rulesForApp(app: App, basePath = "/"): AccessRule[] {
  const base = basePath.trim().replace(/\/+$/, "");
  const below = (paths: string[]) => paths.map((path) => `${base}${path}`);
  return [
    { name: `${app} for admins`, action: "authenticate", sources: [], paths: below(rules[app].admin) },
    ...(rules[app].changes ?? []).map(({ methods, paths }): AccessRule => ({
      name: `${app} for admins`,
      action: "authenticate",
      sources: [],
      paths: below(paths),
      methods
    })),
    { name: `${app} app`, action: "allow", sources: [], paths: below(rules[app].open) }
  ];
}

export function letsAppIn(existing: AccessRule[], app: App, basePath = "/") {
  const open = rulesForApp(app, basePath).filter((rule) => rule.action === "allow").flatMap((rule) => rule.paths);
  return existing.some((rule) => rule.action === "allow" && rule.sources.length === 0 && !rule.methods?.length && (rule.paths.length === 0 || open.some((path) => rule.paths.includes(path))));
}
