import { t } from "@/lib/language";
import { servicePublicURL } from "@/lib/service-host";
import type { ServiceKind } from "@/lib/types";

export interface MyApp {
  id: number;
  name: string;
  host: string;
  path: string;
  section?: string;
  down: boolean;
  /** Opening it wakes the machine up. */
  asleep?: boolean;
  needs?: "device" | "certificate";
  kind?: ServiceKind;
  pinned: boolean;
  opened_at?: string;
}

const FEW = 8;
const RECENT = 4;

export function appURL(app: MyApp) {
  return servicePublicURL({ hostname: app.host, path: app.path });
}

/** The line below the name. Only what is wrong stands out. */
export function noteOf(app: MyApp): { text: string; tone?: "wrong" | "wrap" } {
  if (app.needs) return { text: t(app.needs === "device" ? "home.needsDevice" : "home.needsCertificate"), tone: "wrap" };
  if (app.asleep) return { text: t("home.asleep") };
  return app.down ? { text: t("home.down"), tone: "wrong" } : { text: app.host };
}

function recentlyOpened(apps: MyApp[]) {
  return [...apps].sort((a, b) => (b.opened_at ?? "").localeCompare(a.opened_at ?? "")).slice(0, RECENT);
}

/** Pinned apps are at the top. Without any, all of them when they are few, or the ones opened last. */
export function arrange(apps: MyApp[]) {
  const pinned = apps.filter((app) => app.pinned);
  const top = pinned.length > 0 ? pinned : apps.length <= FEW ? apps : recentlyOpened(apps);
  const sections = new Map<string, MyApp[]>();
  for (const app of apps) {
    if (!top.includes(app)) {
      const label = app.section ?? "";
      sections.set(label, [...(sections.get(label) ?? []), app]);
    }
  }
  const rest = [...sections].map(([label, items]) => ({ label, apps: items })).sort((a, b) => Number(!a.label) - Number(!b.label) || a.label.localeCompare(b.label));
  const single = rest.length === 1 ? t("home.all") : t("home.other");
  return { top, rest: rest.map((section) => ({ ...section, label: section.label || single })) };
}

export function matching(apps: MyApp[], query: string) {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return apps.filter((app) => words.every((word) => `${app.name} ${app.host} ${app.section ?? ""}`.toLowerCase().includes(word)));
}
