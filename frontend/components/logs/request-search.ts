import type { AccessLogEntry } from "@/lib/types";

export interface RequestFilters {
  search: string;
  outcome: string | null;
  service: string | null;
  host: string;
  ip: string;
  countries: string[];
  operators: number[];
}

export const noFilters: RequestFilters = { search: "", outcome: null, service: null, host: "", ip: "", countries: [], operators: [] };

type Query = Partial<Record<"host" | "status" | "ip" | "q" | "outcome" | "service_id" | "country" | "asn", string>>;

const STATUS = /^[1-5](xx|\d\d)$/i;
const IPV4 = /^\d{1,3}\.(\d{1,3}\.?){0,3}$/;
const IPV6 = /^[0-9a-f]*:[0-9a-f]*:[0-9a-f:.]*$/i;

/**
 * Turns the filters into API queries. The API searches host and path with
 * separate parameters, so a word that can be either needs one query for each.
 */
export function requestQueries(filters: RequestFilters): Query[] {
  const base: Query = {};
  if (filters.outcome) base.outcome = filters.outcome;
  if (filters.service) base.service_id = filters.service;
  if (filters.host.trim()) base.host = filters.host.trim();
  if (filters.ip.trim()) base.ip = filters.ip.trim();
  if (filters.countries.length > 0) base.country = filters.countries.join(",");
  if (filters.operators.length > 0) base.asn = filters.operators.join(",");

  const words: string[] = [];
  for (const word of filters.search.split(/\s+/).filter(Boolean)) {
    if (!base.status && STATUS.test(word)) base.status = word.toLowerCase();
    else if (!base.ip && (IPV4.test(word) || IPV6.test(word))) base.ip = word;
    else words.push(word);
  }
  if (words.length === 0) return [base];

  const queries: Query[] = [{ ...base, q: words.join(" ") }];
  if (base.host) return queries;
  for (const [index, word] of words.entries()) {
    if (word.startsWith("/") || word.includes("@")) continue;
    const [host, ...path] = word.split("/");
    const rest = [...(path.length > 0 ? [`/${path.join("/")}`] : []), ...words.filter((_, other) => other !== index)].join(" ");
    queries.push(rest ? { ...base, host, q: rest } : { ...base, host });
  }
  return queries;
}

/** Go leaves out trailing zeros in timestamps, so they do not compare as plain text. */
function stamp(entry: AccessLogEntry) {
  const [seconds, fraction = ""] = entry.time.replace("Z", "").split(".");
  return `${seconds}.${fraction.padEnd(9, "0")}`;
}

export function entryKey(entry: AccessLogEntry) {
  return `${entry.time} ${entry.request_id} ${entry.host}${entry.path}`;
}

/** Joins lists without duplicates, newest first. */
export function mergeEntries(...lists: AccessLogEntry[][]) {
  const byKey = new Map(lists.flat().map((entry) => [entryKey(entry), entry]));
  return [...byKey.values()].sort((a, b) => (stamp(a) < stamp(b) ? 1 : stamp(a) > stamp(b) ? -1 : 0));
}

/**
 * Joins the first pages of several queries. A full page may have more behind
 * its last entry, so everything older than that waits for the next page.
 */
export function joinPages(pages: AccessLogEntry[][], size: number) {
  const full = pages.filter((page) => page.length >= size);
  const merged = mergeEntries(...pages);
  if (full.length === 0) return { items: merged, more: false };
  const [bound] = full.map((page) => stamp(page[page.length - 1])).sort().reverse();
  return { items: merged.filter((entry) => stamp(entry) >= bound), more: true };
}
