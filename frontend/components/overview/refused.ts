import { parseDetails } from "@/components/audit/audit-events";
import { resultOfDetails } from "@/components/logs/request-result";
import type { AuditLog, Service } from "@/lib/types";

const attempts: Record<string, string> = {
  login_failed: "wrong password",
  otp_login_failed: "wrong code by email",
  sso_login_failed: "single sign-on failed",
  break_glass_login_failed: "emergency sign-in failed",
  route_pin_failed: "wrong PIN",
  route_email_code_verify_failed: "wrong code by email"
};

export interface Refusal {
  key: number;
  time: string;
  title: string;
  text: string;
  service?: Service;
  /** How often the same thing happened, `time` is the latest. */
  count: number;
}

/** Turned away visitors and failed sign-ins, newest first. */
export function refusalsOf(logs: AuditLog[], services: Service[]): Refusal[] {
  const all = logs
    .filter((item) => item.action === "proxy_access" || attempts[item.action])
    .sort((a, b) => Date.parse(b.timestamp) - Date.parse(a.timestamp))
    .map((item) => {
      const details = parseDetails(item.details);
      const field = (name: string) => {
        const value = details && typeof details === "object" ? details[name] : undefined;
        return typeof value === "string" ? value : "";
      };
      const service = services.find((candidate) => item.resource_type === "service" && candidate.id === item.resource_id);
      const result = resultOfDetails(details && typeof details === "object" ? details : {}, item.status_code);
      const reason = attempts[item.action] ?? result.replace(/^Refused,? (by )?/, "");
      return {
        key: item.id,
        time: item.timestamp,
        title: service?.name ?? (item.resource_type === "auth" ? "Portlyn" : (item.host ?? "Unknown address")),
        text: [field("email"), item.remote_addr, reason].filter(Boolean).join(", "),
        service,
        count: 1
      };
    });
  const grouped = new Map<string, Refusal>();
  for (const item of all) {
    const same = grouped.get(`${item.title} ${item.text}`);
    if (same) {
      same.count += 1;
    } else {
      grouped.set(`${item.title} ${item.text}`, item);
    }
  }
  return [...grouped.values()];
}
