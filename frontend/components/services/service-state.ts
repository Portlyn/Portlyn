import type { Tone } from "@/components/ui/status";
import type { Service } from "@/lib/types";

/** Nodes ask for new targets once a minute. */
const NODE_DELAY_MS = 90_000;

export function serviceState(service: Service, now = Date.now()): { tone: Tone; label: string } {
  if (!service.enabled) return { tone: "off", label: "Paused" };
  if (service.service_status === "maintenance") return { tone: "warn", label: "Maintenance" };
  if (service.service_status === "redirect") return { tone: "ok", label: "Redirect" };
  if (service.service_status === "healthy") return { tone: "ok", label: "Online" };
  if (service.service_status !== "unhealthy") return { tone: "wait", label: "Not checked yet" };
  const changed = service.last_deployed_at ? new Date(service.last_deployed_at).getTime() : 0;
  if (service.node_id && now - changed < NODE_DELAY_MS) return { tone: "wait", label: "Waiting for node" };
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

export function targetProblem({ host, port }: TargetParts): Partial<Record<"host" | "port", string>> {
  const problems: Partial<Record<"host" | "port", string>> = {};
  if (!/^[^\s/@?#]+$/.test(host.trim())) problems.host = "Host name or IP address";
  const number = Number(port);
  if (port.trim() && !(Number.isInteger(number) && number >= 1 && number <= 65535)) problems.port = "1 to 65535";
  return problems;
}
