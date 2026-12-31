import type { Tone } from "@/components/ui/status";
import type { Service, ServiceTarget } from "@/lib/types";

/** Nodes ask for new targets once a minute. */
const NODE_DELAY_MS = 90_000;
/** As long as the hub keeps visitors waiting. */
const WAKE_MS = 5 * 60_000;

export function waitsForNode(service: Service, now: number) {
  const changed = service.last_deployed_at ? new Date(service.last_deployed_at).getTime() : 0;
  return now - changed < NODE_DELAY_MS;
}

export function isWaking(target: Pick<ServiceTarget, "status" | "woken_at">, now = Date.now()) {
  return target.status !== "healthy" && !!target.woken_at && now - new Date(target.woken_at).getTime() < WAKE_MS;
}

export function serviceState(service: Service, now = Date.now()): { tone: Tone; label: string } {
  if (!service.enabled) return { tone: "off", label: "Paused" };
  if (service.service_status === "maintenance") return { tone: "warn", label: "Maintenance" };
  if (service.service_status === "redirect") return { tone: "ok", label: "Redirect" };
  if (service.service_status === "healthy") return { tone: "ok", label: "Online" };
  if (service.targets?.some((target) => isWaking(target, now))) return { tone: "wait", label: "Waking up" };
  if (service.service_status === "asleep") return { tone: "off", label: "Asleep" };
  if (service.service_status !== "unhealthy") return { tone: "wait", label: "Not checked yet" };
  if (service.node_id && waitsForNode(service, now)) return { tone: "wait", label: "Waiting for node" };
  return { tone: "bad", label: "No answer" };
}

/** Turns the message of the health check into something a person can act on. */
export function answerProblem(error: string | undefined) {
  const text = error ?? "";
  if (/connection refused/i.test(text)) return "Nothing runs at this address.";
  if (/no such host|could not be resolved/i.test(text)) return "The host name is unknown.";
  if (/deadline exceeded|timeout/i.test(text)) return "No answer within 1.5 seconds.";
  if (/certificate|x509|tls/i.test(text)) return "The certificate of the target is not trusted.";
  const status = /returned status (\d{3})/.exec(text)?.[1];
  if (status) return `The target answers with error ${status}.`;
  return "The target does not answer.";
}

export interface TargetParts {
  scheme: "http" | "https";
  host: string;
  port: string;
  path: string;
}

export function splitTarget(url: string | undefined): TargetParts {
  try {
    const parsed = new URL(url || "");
    return {
      scheme: parsed.protocol === "https:" ? "https" : "http",
      host: parsed.hostname.replace(/^\[|\]$/g, ""),
      port: parsed.port,
      path: parsed.pathname === "/" ? "" : parsed.pathname
    };
  } catch {
    return { scheme: "http", host: "", port: "", path: "" };
  }
}

export function joinTarget({ scheme, host, port, path }: TargetParts) {
  const name = host.trim();
  const bracketed = name.includes(":") && !name.startsWith("[") ? `[${name}]` : name;
  const suffix = path.trim() && !path.trim().startsWith("/") ? `/${path.trim()}` : path.trim();
  return `${scheme}://${bracketed}${port.trim() ? `:${port.trim()}` : ""}${suffix}`;
}

export function targetProblem({ host, port, mac }: TargetParts & { mac?: string }): Partial<Record<"host" | "port" | "mac", string>> {
  const problems: Partial<Record<"host" | "port" | "mac", string>> = {};
  if (mac?.trim() && !/^([0-9a-f]{2}[:-]){5}[0-9a-f]{2}$/i.test(mac.trim())) problems.mac = "Like 00:11:32:aa:bb:cc";
  if (!/^[^\s/@?#]+$/.test(host.trim())) problems.host = "Host name or IP address";
  const number = Number(port);
  if (port.trim() && !(Number.isInteger(number) && number >= 1 && number <= 65535)) problems.port = "1 to 65535";
  return problems;
}
