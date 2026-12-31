import type { Tone } from "@/components/ui/status";
import type { Service } from "@/lib/types";

/** Nodes ask for new targets once a minute. */
const NODE_DELAY_MS = 90_000;

export function serviceState(service: Service, now = Date.now()): { tone: Tone; label: string } {
  if (!service.enabled) return { tone: "off", label: "Paused" };
  if (service.kind === "vnc") return { tone: "off", label: "Not checked" };
  if (service.service_status === "healthy") return { tone: "ok", label: "Online" };
  if (service.service_status !== "unhealthy") return { tone: "wait", label: "Not checked yet" };
  const changed = service.last_deployed_at ? new Date(service.last_deployed_at).getTime() : 0;
  if (service.node_id && now - changed < NODE_DELAY_MS) return { tone: "wait", label: "Waiting for node" };
  return { tone: "bad", label: "No answer" };
}

/** Turns the message of the health check into something a person can act on. */
export function answerProblem(error: string | undefined) {
  const text = error ?? "";
  if (/^wrong_protocol$/.test(text)) return "No SSH server answers at this address.";
  if (/^node_offline$/.test(text)) return "The node is offline.";
  if (/^target_blocked$/.test(text)) return "Portlyn is not allowed to connect to this address.";
  if (/connection refused|^target_refused$/i.test(text)) return "Nothing runs at this address.";
  if (/no such host|could not be resolved/i.test(text)) return "The host name is unknown.";
  if (/deadline exceeded|timeout/i.test(text)) return "No answer within 1.5 seconds.";
  if (/certificate|x509|tls/i.test(text)) return "The certificate of the target is not trusted.";
  const status = /returned status (\d{3})/.exec(text)?.[1];
  if (status) return `The target answers with error ${status}.`;
  return "The target does not answer.";
}

export type TargetScheme = "http" | "https" | "ssh" | "vnc";

export const usualPorts: Record<TargetScheme, string> = { http: "80", https: "443", ssh: "22", vnc: "5900" };

/** SSH and VNC open in the browser and always need an account. */
export const isTerminal = (scheme: string | undefined) => scheme === "ssh" || scheme === "vnc";

const schemes = Object.keys(usualPorts) as TargetScheme[];

export interface TargetParts {
  scheme: TargetScheme;
  host: string;
  port: string;
  path: string;
}

export function splitTarget(url: string | undefined): TargetParts {
  try {
    const parsed = new URL(url || "");
    return {
      scheme: schemes.find((scheme) => parsed.protocol === `${scheme}:`) ?? "http",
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
  if (isTerminal(scheme)) return `${scheme}://${bracketed}:${port.trim() || usualPorts[scheme]}`;
  const suffix = path.trim() && !path.trim().startsWith("/") ? `/${path.trim()}` : path.trim();
  return `${scheme}://${bracketed}${port.trim() ? `:${port.trim()}` : ""}${suffix}`;
}

export function targetProblem({ host, port }: TargetParts): Partial<Record<"host" | "port", string>> {
  const problems: Partial<Record<"host" | "port", string>> = {};
  if (!/^[^\s/@?#]+$/.test(host.trim())) problems.host = "Host name or IP address";
  const number = Number(port);
  if (port.trim() && !(Number.isInteger(number) && number >= 1 && number <= 65535)) problems.port = "1 to 65535";
  return problems;
}
