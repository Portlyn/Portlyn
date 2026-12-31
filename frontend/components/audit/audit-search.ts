export interface AuditFilters {
  search: string;
  resource: string | null;
  user: string | null;
  method: string | null;
  from: string;
  to: string;
}

export const noFilters: AuditFilters = { search: "", resource: null, user: null, method: null, from: "", to: "" };

const FILLER = new Set(["in", "on", "for", "the", "a", "with"]);

/** Written as shown in the list, stored as for example "login_failed". */
function stem(word: string) {
  const plain = word.toLowerCase().replaceAll("%", "").replaceAll("-", "");
  if (/^sign(ed|in|s|ing)?$/.test(plain) || plain === "login") return "login";
  if (plain === "email" || plain === "code") return "otp";
  if (plain === "wrong" || plain === "rejected" || plain === "failed") return "fail";
  if (plain === "twofactor") return "mfa";
  return plain.length > 4 ? plain.replace(/ed$/, "") : plain;
}

function actionPattern(words: string[]) {
  const stems = [...new Set(words.filter((word) => !FILLER.has(word.toLowerCase())).map(stem))].filter(Boolean);
  const order = stems.filter((part) => part !== "fail").concat(stems.includes("fail") ? ["fail"] : []);
  return order.length > 0 ? `%${order.join("%")}%` : "";
}

function dayStart(value: string, offset = 0) {
  const [year, month, day] = value.split("-").map(Number);
  return Math.floor(new Date(year, month - 1, day + offset).getTime() / 1000);
}

/** The query for a page of the audit log. `users` maps IDs to email addresses. */
export function auditQuery(filters: AuditFilters, users: Map<number, string>, offset: number, limit: number) {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset) });
  if (filters.resource) params.set("resource_type", filters.resource);
  if (filters.user) params.set("user_id", filters.user);
  if (filters.method) params.set("method", filters.method);
  if (filters.from) params.set("from", String(dayStart(filters.from)));
  if (filters.to) params.set("to", String(dayStart(filters.to, 1) - 1));

  const words: string[] = [];
  for (const word of filters.search.split(/\s+/).filter(Boolean)) {
    if (/^[1-5]\d\d$/.test(word)) {
      params.set("status_code", word);
    } else if (word.includes("@")) {
      const match = [...users].find(([, email]) => email.toLowerCase().includes(word.toLowerCase()));
      params.set("user_id", String(match?.[0] ?? 0));
    } else if (/[.:]/.test(word)) {
      params.set("host", word.toLowerCase());
    } else {
      words.push(word);
    }
  }
  const pattern = actionPattern(words);
  if (pattern) params.set("action_like", pattern);
  return params.toString();
}
