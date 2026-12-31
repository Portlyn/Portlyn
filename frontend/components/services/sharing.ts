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
  method: "account" | "pin" | "email_code" | "link";
  link_id: number | null;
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
  link: "Link"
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

export function guestsText(count: number) {
  return count === 0 ? "Nobody can open it any more." : `${plural(count, "visitor")} ${count === 1 ? "loses" : "lose"} access right away.`;
}

export function visitorName(visit: Visit, links: SharedLink[]) {
  if (visit.own) return `${visit.email} (you)`;
  if (visit.email) return visit.email;
  return visit.method === "link" ? linkName(links.find((link) => link.id === visit.link_id)) : "Guest";
}

export function visitorPlace(visit: Pick<Visit, "user_agent" | "remote_addr" | "country">) {
  return [describeAgent(visit.user_agent), visit.remote_addr, visit.country && countryName(visit.country)].filter(Boolean).join(", ");
}

/** What happens beyond the end of the visit itself. */
export function endVisitText(visit: Visit, links: SharedLink[]) {
  if (visit.own) return "You are signed out here too.";
  if (visit.method === "account") return `${visit.email} is signed out in this browser, on all services.`;
  if (visit.method === "pin") return "The PIN still works.";
  if (visit.method === "email_code") return "A new code lets them in again.";
  const link = links.find((item) => item.id === visit.link_id);
  return link && (link.max_uses === 0 || link.uses < link.max_uses) ? "The link still works." : "The link is used up.";
}
