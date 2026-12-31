import type { Tone } from "@/components/ui/status";
import type { DomainDNS, NameState } from "@/lib/types";

/** Where a name leads, in the words of the domain list. */
export function nameState(state: NameState, addresses: string[]): { tone: Tone; text: string; short?: string } {
  switch (state) {
    case "here":
      return { tone: "ok", text: "Points here" };
    case "missing":
      return { tone: "bad", text: "No record" };
    case "cloudflare":
      return { tone: "ok", text: "Behind Cloudflare" };
    case "private":
      return { tone: "warn", text: `Points to ${addresses[0]}, a local address`, short: "Local address" };
    case "elsewhere":
      return { tone: "bad", text: `Points to ${addresses[0]}`, short: "Points elsewhere" };
    default:
      return { tone: "wait", text: "Not known" };
  }
}

/** The names whose records an admin still has to change. */
export function openNames(dns: DomainDNS) {
  return dns.names.filter((item) => item.state !== "here" && item.state !== "cloudflare" && item.state !== "unknown");
}

export function rootOrSubdomain(name: string): "root" | "subdomain" {
  return name.split(".").length > 2 ? "subdomain" : "root";
}
