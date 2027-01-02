import type { Tone } from "@/components/ui/status";
import { formatDateTime, formatRelative, hasDate, LOCALE } from "@/lib/format";
import type { SystemOverview } from "@/lib/types";

export interface Problem {
  key: string;
  tone: Extract<Tone, "bad" | "warn">;
  title: string;
  text?: string;
  area: string;
  href?: string;
  /** ID or name of the service it is about. */
  service?: number | string;
}

const settingsWarnings: Record<string, { title: string; area: string }> = {
  smtp_incomplete: { title: "The email server is not completely set up", area: "email" }
};

/** Email codes are on from the start. Without a server they are not offered, services that need them are listed by name. */
const choices = new Set(["admin_mfa_required", "otp_without_smtp"]);

/** Names of the first three and how many more there are. */
function listed(names: string[]) {
  const shown = names.slice(0, 3).join(", ");
  return names.length > 3 ? `${shown} and ${names.length - 3} more` : shown;
}

const hiddenVisitors: Record<string, string> = {
  visitors_hidden_by_container: "Run the container with host networking.",
  visitors_hidden: "Let the proxy in front send X-Forwarded-For and add its address to TRUSTED_PROXY_CIDRS.",
  proxy_not_trusted: "Add the address of this proxy to TRUSTED_PROXY_CIDRS."
};

function hiddenProblem({ code, address }: SystemOverview["warnings"]["config"][number]): Problem | null {
  const fix = hiddenVisitors[code];
  if (!fix) return null;
  const title = code === "proxy_not_trusted" ? `A proxy at ${address} hides who your visitors are` : `All visitors seem to come from ${address}`;
  return { key: `config-${code}-${address}`, tone: "warn", title, text: `${fix} Country rules, limits and join links do not work until then.`, area: "Server" };
}

function databaseProblem({ code, names, built_at }: SystemOverview["warnings"]["config"][number], now: number): Problem | null {
  const base = { key: `config-${code}`, area: "Settings", href: "/settings?area=network" };
  if (code === "country_database_missing") {
    return { ...base, tone: "bad", title: `${listed(names ?? [])} cannot be opened from the internet`, text: "The country database is not loaded" };
  }
  if (code === "accounts_waiting") {
    return { key: `config-${code}`, tone: "warn", title: `${listed(names ?? [])} ${names?.length === 1 ? "waits" : "wait"} for approval`, area: "Users", href: "/users" };
  }
  if (code === "country_database_outdated") {
    return { ...base, tone: "warn", title: "The country database is out of date", text: `Last update ${formatRelative(built_at, "", now)}` };
  }
  return null;
}

const clusterTitles: Record<string, string> = {
  tls_disabled: "HTTPS is turned off",
  https_port_taken: "Another program uses the port for HTTPS",
  setup_file_failed: "The setup file could not be applied",
  redis_fallback: "Redis cannot be reached, limits only count on this server"
};

const serviceReasons: Record<string, string> = {
  target_probe_failed: "The target did not respond",
  not_deployed: "Not deployed yet",
  invalid_target_url: "The target address is not valid"
};

/** Being public or behind a PIN is a choice. Only what is likely a mistake counts. */
function accessMistake({ name, reasons }: SystemOverview["warnings"]["risky_services"][number]) {
  if (reasons.includes("oidc_only without active oidc")) {
    return { title: `Nobody can open ${name}`, text: "It needs single sign-on, which is turned off" };
  }
  if (reasons.includes("email code without smtp/otp")) {
    return { title: `Nobody can open ${name}`, text: "It needs codes by email, which cannot be sent" };
  }
  if (reasons.includes("public access") && reasons.includes("admin-like target")) {
    return { title: `${name} is open to everyone`, text: "It looks like an admin page" };
  }
  return null;
}

function sinceText(value: string, now: number) {
  const date = new Date(value);
  return date.toDateString() === new Date(now).toDateString()
    ? date.toLocaleTimeString(LOCALE, { timeStyle: "short" })
    : formatDateTime(value);
}

function certificateProblems({ warnings }: SystemOverview, now: number): Problem[] {
  const items = new Map([...warnings.expiring_certificates, ...warnings.failed_certificates].map((item) => [item.id, item]));
  return [...items.values()].map((item): Problem => {
    const name = item.primary_domain || item.domain?.name || `#${item.id}`;
    const base = { key: `certificate-${item.id}`, area: "Certificate", href: `/certificates?id=${item.id}` };
    const when = formatRelative(item.expires_at, "", now);
    if (hasDate(item.expires_at) && Date.parse(item.expires_at) < now) {
      return { ...base, tone: "bad", title: `Certificate for ${name} has expired`, text: item.last_error || `Expired ${when}` };
    }
    if (item.status === "failed" || item.last_error) {
      return { ...base, tone: "bad", title: `Certificate for ${name} could not be issued`, text: item.last_error };
    }
    const text = item.imported ? "Import a new file" : item.is_auto_renew ? "Not renewed yet" : "Automatic renewal is off";
    return { ...base, tone: "warn", title: `Certificate for ${name} expires ${when}`, text };
  });
}

/** Everything that is wrong or risky right now, errors first. */
export function problemsOf(overview: SystemOverview, now = Date.now()): Problem[] {
  const { warnings, health } = overview;
  const dependencies = health.readyz
    .filter((item) => item.level !== "ok")
    .map((item): Problem => ({ key: `ready-${item.name}`, tone: "bad", title: `The ${item.name} does not answer`, text: item.summary, area: "Server" }));
  const nodes = warnings.offline_nodes.map(
    (node): Problem => ({
      key: `node-${node.id}`,
      tone: "bad",
      title: hasDate(node.last_heartbeat_at) ? `${node.name} is offline` : `${node.name} has not connected yet`,
      text: node.last_heartbeat_error || (hasDate(node.last_heartbeat_at) ? `Last seen ${formatRelative(node.last_heartbeat_at, "", now)}` : undefined),
      area: "Node",
      href: "/nodes"
    })
  );
  const services = health.services
    .filter((item) => item.level !== "ok")
    .map(
      (item): Problem => ({
        key: `service-${item.name}`,
        tone: item.level === "error" ? "bad" : "warn",
        title: item.reason === "not_deployed" ? `${item.name} is not deployed` : `${item.name} does not answer`,
        text: hasDate(item.since) ? `Since ${sinceText(item.since, now)}` : (serviceReasons[item.reason ?? ""] ?? item.summary),
        area: "Service",
        href: item.service_id ? `/services/detail?id=${item.service_id}` : "/services",
        service: item.service_id ?? item.name
      })
    );
  const cluster = health.cluster
    .filter((item) => item.level !== "ok" && item.reason !== "offline_nodes")
    .map((item): Problem => {
      const known = clusterTitles[item.reason ?? ""];
      const text = item.reason === "setup_file_failed" || !known ? item.summary : undefined;
      return { key: `cluster-${item.name}`, tone: item.level === "error" ? "bad" : "warn", title: known ?? item.name, text, area: "Server" };
    });
  const settings = warnings.config
    .filter((item) => !choices.has(item.code))
    .map((item): Problem => {
      const problem = databaseProblem(item, now) ?? hiddenProblem(item);
      if (problem) return problem;
      const known = settingsWarnings[item.code];
      return {
        key: `config-${item.code}`,
        tone: "warn",
        title: known?.title ?? item.message,
        area: "Settings",
        href: known ? `/settings?area=${known.area}` : "/settings"
      };
    });
  const mistakes = warnings.risky_services.flatMap((service): Problem[] => {
    const mistake = accessMistake(service);
    if (!mistake) return [];
    return [{ ...mistake, key: `access-${service.id}`, tone: "warn", area: "Service", href: `/services/detail?id=${service.id}`, service: service.id }];
  });
  const all = [...dependencies, ...certificateProblems(overview, now), ...nodes, ...services, ...cluster, ...settings, ...mistakes];
  return [...all.filter((item) => item.tone === "bad"), ...all.filter((item) => item.tone === "warn")];
}
