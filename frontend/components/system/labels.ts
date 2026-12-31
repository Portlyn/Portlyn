import type { UpdateStatus } from "@/lib/types";

const names: Record<string, string> = {
  letsencrypt_prod: "Let's Encrypt",
  letsencrypt_staging: "Let's Encrypt test server",
  "http-01": "HTTP",
  "dns-01": "DNS",
  cloudflare: "Cloudflare",
  hetzner: "Hetzner",
  route53: "Route 53",
  digitalocean: "DigitalOcean",
  token: "Token",
  mtls: "Client certificate",
  mixed: "Token or client certificate"
};

export function nameList(values: string[], empty = "None") {
  return values.length > 0 ? values.map((value) => names[value] ?? value).join(", ") : empty;
}

export function onOff(value: boolean | undefined) {
  return value ? "On" : "Off";
}

export function yesNo(value: boolean | undefined) {
  return value ? "Yes" : "No";
}

/** Listen addresses such as ":8080" mean every address of the machine. */
export function listenLabel(address: string | undefined) {
  if (!address) return "Off";
  return address.startsWith(":") ? `Port ${address.slice(1)}` : address;
}

export function durationLabel(seconds: number | undefined) {
  if (!seconds) return "Not set";
  const units: Array<[number, string]> = [
    [86_400, "day"],
    [3600, "hour"],
    [60, "minute"],
    [1, "second"]
  ];
  const [size, unit] = units.find(([candidate]) => seconds >= candidate && seconds % candidate === 0) ?? [1, "second"];
  const count = seconds / size;
  return `${count} ${unit}${count === 1 ? "" : "s"}`;
}

export function updateLabel(update: UpdateStatus) {
  if (update.update_available) return `Version ${update.latest_version} is available`;
  if (!update.enabled) return "Not checked for";
  return update.latest_version ? "None" : "Not known yet";
}

export function sizeLabel(bytes: number) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  const step = bytes < 1 ? 0 : Math.min(Math.floor(Math.log(bytes) / Math.log(1000)), units.length - 1);
  const value = bytes / 1000 ** step;
  return `${value < 10 && step > 0 ? value.toFixed(1) : Math.round(value)} ${units[step]}`;
}
