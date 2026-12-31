import { plural } from "@/components/domains/plural";
import { describeAgent } from "@/components/users/users";
import { countryName } from "@/lib/countries";
import { formatRelative } from "@/lib/format";

export interface SharedLink {
  id: number;
  name: string;
  /** 0 for no limit. */
  max_uses: number;
  uses: number;
  expires_at: string | null;
  last_used_at: string | null;
}

export interface Visit {
  id: string;
  method: "account" | "pin" | "email_code" | "link" | "device" | "key" | "certificate";
  link_id: number | null;
  /** The device, key or certificate that lets the visitor in. */
  source_id: number | null;
  source_name: string;
  email: string;
  remote_addr: string;
  user_agent: string;
  country: string;
  first_seen_at: string;
  last_seen_at: string;
  own: boolean;
}

export const methodLabels: Record<Visit["method"], string> = {
  account: "Account",
  pin: "PIN",
  email_code: "Email code",
  link: "Link",
  device: "Device",
  key: "Key",
  certificate: "Certificate"
};

export type End = "tonight" | "day" | "week" | "date" | "never";
export type People = "one" | "several" | "any";

export interface ShareDraft {
  name: string;
  end: End;
  /** The last day as 2026-12-31. */
  date: string;
  people: People;
  count: string;
}

const NIGHT_ENDS = 4;
export const MAX_PEOPLE = 1000;

/** A party goes on after midnight, so a night ends at four, but never within the next hour. */
export function endOfNight(now: Date) {
  const end = new Date(now.getFullYear(), now.getMonth(), now.getDate(), NIGHT_ENDS);
  if (end.getTime() - now.getTime() < 3_600_000) {
    end.setDate(end.getDate() + 1);
  }
  return end;
}

/** Null stands for no end, undefined for a date that is missing or over. */
export function endOf(draft: Pick<ShareDraft, "end" | "date">, now: Date): Date | null | undefined {
  const later = (days: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() + days, now.getHours(), now.getMinutes(), now.getSeconds());
  switch (draft.end) {
    case "tonight":
      return endOfNight(now);
    case "day":
      return later(1);
    case "week":
      return later(7);
    case "never":
      return null;
    case "date": {
      const [year, month, day] = draft.date.split("-").map(Number);
      const end = new Date(year, month - 1, day + 1);
      return end > now ? end : undefined;
    }
  }
}

/** Zero stands for no limit, undefined for a number that makes no sense. */
export function peopleOf(draft: Pick<ShareDraft, "people" | "count">) {
  if (draft.people === "one") return 1;
  if (draft.people === "any") return 0;
  const count = Number(draft.count);
  return Number.isInteger(count) && count >= 1 && count <= MAX_PEOPLE ? count : undefined;
}

/** The day in the time zone of the browser, as a date field expects it. */
export function dayOf(value: Date) {
  return [value.getFullYear(), value.getMonth() + 1, value.getDate()].map((part) => String(part).padStart(2, "0")).join("-");
}

export function linkName(link: Pick<SharedLink, "name"> | undefined) {
  return link?.name || "Shared link";
}

export function usesText({ uses, max_uses }: Pick<SharedLink, "uses" | "max_uses">) {
  return max_uses > 0 ? `${uses} of ${max_uses}` : String(uses);
}

export function endText(link: Pick<SharedLink, "expires_at">) {
  return link.expires_at ? `Ends ${formatRelative(link.expires_at)}` : "No end";
}

/** For phones, where the columns with it are hidden. */
export function openedText(link: Pick<SharedLink, "uses" | "max_uses" | "last_used_at">) {
  if (!link.last_used_at) return "Not opened yet";
  const times = link.max_uses > 0 ? `${usesText(link)} times` : plural(link.uses, "time");
  return `Opened ${times}, last ${formatRelative(link.last_used_at)}`;
}

export function guestsText(count: number) {
  return count === 0 ? "Nobody can open it any more." : `${plural(count, "visitor")} ${count === 1 ? "loses" : "lose"} access right away.`;
}

export function visitorName(visit: Visit, links: SharedLink[]) {
  if (visit.own) return `${visit.email} (you)`;
  if (visit.email) return visit.email;
  if (visit.source_id) return visit.source_name;
  return visit.method === "link" ? linkName(links.find((link) => link.id === visit.link_id)) : "Guest";
}

export function visitorPlace(visit: Pick<Visit, "email" | "source_name" | "user_agent" | "remote_addr" | "country">) {
  return [visit.email && visit.source_name, describeAgent(visit.user_agent), visit.remote_addr, visit.country && countryName(visit.country)].filter(Boolean).join(", ");
}

export interface VisitEnd {
  title: string;
  text: string;
  confirm: string;
  path: string;
  method: "DELETE" | "PATCH" | "POST";
  body?: string;
}

/** A device, a key or a certificate would let the visitor in again right away. */
export function visitEnd(visit: Visit, links: SharedLink[], service: { id: number }): VisitEnd {
  const base = `/api/v1/services/${service.id}`;
  switch (visit.method) {
    case "device":
      return {
        title: `Block ${visit.source_name}?`,
        text: "The device can no longer connect.",
        confirm: "Block",
        path: `/api/v1/clients/${visit.source_id}`,
        method: "PATCH",
        body: JSON.stringify({ enabled: false })
      };
    case "key":
      return {
        title: `Revoke ${visit.source_name}?`,
        text: "Apps that use this key lose access at once.",
        confirm: "Revoke",
        path: `${base}/keys/${visit.source_id}`,
        method: "DELETE"
      };
    case "certificate":
      return {
        title: `Revoke ${visit.source_name}?`,
        text: "The device loses access at once.",
        confirm: "Revoke",
        path: `/api/v1/client-certificates/${visit.source_id}/revoke`,
        method: "POST"
      };
    default:
      return {
        title: `End the visit of ${visitorName(visit, links)}?`,
        text: endVisitText(visit, links),
        confirm: "End",
        path: `${base}/visits/${encodeURIComponent(visit.id)}`,
        method: "DELETE"
      };
  }
}

/** What happens beyond the end of the visit itself. */
export function endVisitText(visit: Visit, links: SharedLink[]) {
  if (visit.own) return "You are signed out here too.";
  if (visit.method === "account") return `${visit.email} is signed out in that browser, on all services.`;
  if (visit.method === "pin") return "The PIN still works.";
  if (visit.method === "email_code") return "A new code lets them in again.";
  const link = links.find((item) => item.id === visit.link_id);
  return link && (link.max_uses === 0 || link.uses < link.max_uses) ? "The link still works." : "The link is used up.";
}
