import type { TagParseResult } from "@/lib/access-rules";

const V4 = /^\d{1,3}(\.\d{1,3}){3}$/;
const V6 = /^(?=.*:)[0-9a-f:.]+$/i;

/** One IP address, without a range. The hub checks whether it belongs to the internet. */
export function parseIPAddress(raw: string): TagParseResult {
  const value = raw.trim().toLowerCase();
  const valid = V4.test(value) ? value.split(".").every((part) => Number(part) <= 255) : V6.test(value);
  return valid ? { value } : { error: `${raw.trim()} is not an IP address` };
}

const LOCAL = /^(0|10|127|169\.254|192\.168|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])|172\.(1[6-9]|2\d|3[01]))\./;

/** The address of the server when somebody opened the dashboard by its public IPv4 address. */
export function publicAddressOf(host: string) {
  return V4.test(host) && !LOCAL.test(host) ? host : "";
}
