import type { AccessLogEntry } from "@/lib/types";

export interface RequestFilters {
  search: string;
  outcome: string | null;
  service: string | null;
  method: string | null;
  user: string | null;
  device: string | null;
  host: string;
  ip: string;
  /** Local time as the browser's date field writes it. */
  until: string;
  countries: string[];
  operators: number[];
}

export const noFilters: RequestFilters = {
  search: "",
  outcome: null,
  service: null,
  method: null,
  user: null,
  device: null,
  host: "",
  ip: "",
  until: "",
  countries: [],
  operators: []
};

const STATUS = /^[1-5](xx|\d\d)$/i;
const IPV4 = /^\d{1,3}\.(\d{1,3}\.?){0,3}$/;
const IPV6 = /^[0-9a-f]*:[0-9a-f]*:[0-9a-f:.]*$/i;

/** Turns the filters into a query. A status or an address in the search text gets its own parameter. */
export function requestQuery(filters: RequestFilters): Record<string, string> {
  const query: Record<string, string> = {};
  if (filters.outcome) query.outcome = filters.outcome;
  if (filters.service) query.service_id = filters.service;
  if (filters.method) query.method = filters.method;
  if (filters.user) query.user_id = filters.user;
  if (filters.device) query.device_id = filters.device;
  if (filters.host.trim()) query.host = filters.host.trim();
  if (filters.ip.trim()) query.ip = filters.ip.trim();
  if (Number.isFinite(Date.parse(filters.until))) query.before = new Date(filters.until).toISOString();
  if (filters.countries.length > 0) query.country = filters.countries.join(",");
  if (filters.operators.length > 0) query.asn = filters.operators.join(",");

  const words: string[] = [];
  for (const word of filters.search.split(/\s+/).filter(Boolean)) {
    if (!query.status && STATUS.test(word)) query.status = word.toLowerCase();
    else if (!query.ip && (IPV4.test(word) || IPV6.test(word))) query.ip = word;
    else words.push(word);
  }
  if (words.length > 0) query.q = words.join(" ");
  return query;
}

export function entryKey(entry: AccessLogEntry) {
  return `${entry.time} ${entry.request_id} ${entry.host}${entry.path}`;
}

export interface RequestPage {
  items: AccessLogEntry[];
  enabled: boolean;
  /** Where older requests continue. */
  next?: string;
  /** How far back a search got that stopped early. */
  reached?: string;
  newest?: string;
}

const MAX_LIVE = 2000;

/**
 * Puts new requests on top. When more arrived than fit on a page, or the list
 * got too long, the page replaces everything.
 */
export function withNewer(current: RequestPage, page: RequestPage): RequestPage {
  if (page.next || current.items.length + page.items.length > MAX_LIVE) return page;
  return { ...current, enabled: page.enabled, newest: page.newest, items: [...page.items, ...current.items] };
}

export function withOlder(current: RequestPage, page: RequestPage): RequestPage {
  return { ...current, next: page.next, reached: page.reached, items: [...current.items, ...page.items] };
}
