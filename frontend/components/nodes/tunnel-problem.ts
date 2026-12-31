import { ApiError } from "@/lib/api";

export type TunnelSetting = "address" | "port" | "network";

const texts: Record<string, string> = {
  tunnel_address_missing: "Needed so nodes can find this server",
  tunnel_address_invalid: "A name or address such as vpn.example.com",
  tunnel_address_local: "Other machines cannot reach this server under that name",
  tunnel_address_proxied: "This name runs through the Cloudflare proxy, which blocks the tunnel",
  tunnel_network_invalid: "A private network such as 10.42.0.0/16"
};

/** Tells which tunnel setting the hub refused and why. */
export function tunnelProblem(err: unknown): { setting: TunnelSetting; code: string; text: string } | null {
  if (!(err instanceof ApiError)) return null;
  const setting = /^tunnel_(address|port|network)_/.exec(err.code ?? "")?.[1] as TunnelSetting | undefined;
  if (!setting || !err.code) return null;
  return { setting, code: err.code, text: texts[err.code] ?? err.message.charAt(0).toUpperCase() + err.message.slice(1) };
}
