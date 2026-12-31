import type { Tone } from "@/components/ui/status";
import type { ExposureReport } from "@/lib/types";

export interface Finding {
  code: string;
  tone: Extract<Tone, "bad" | "warn" | "off">;
  label: string;
  why: string;
  fix: string;
  /** Page that helps to fix it. The service itself is always linked. */
  page?: "certificates" | "settings";
}

const known: Array<Finding> = [
  {
    code: "auth_not_enforced",
    tone: "bad",
    label: "Opens without signing in",
    why: "The page loaded without an account although the service is not public.",
    fix: "Look for an access rule that lets everyone in."
  },
  {
    code: "dns_not_resolvable",
    tone: "bad",
    label: "Name not found",
    why: "There is no DNS record for this name, so browsers cannot open it.",
    fix: "Create an A or AAAA record that points to this server."
  },
  {
    code: "https_unreachable",
    tone: "bad",
    label: "HTTPS does not answer",
    why: "This server could not open the address over HTTPS.",
    fix: "Check that port 443 leads to this server and that there is a certificate for the name.",
    page: "certificates"
  },
  {
    code: "https_invalid",
    tone: "bad",
    label: "Certificate not trusted",
    why: "The certificate has expired, belongs to another name or was not issued by a known authority. Browsers show a warning.",
    fix: "Request a certificate for this name.",
    page: "certificates"
  },
  {
    code: "https_expiring_soon",
    tone: "warn",
    label: "Certificate expires soon",
    why: "Less than 14 days are left, the automatic renewal should have happened by now.",
    fix: "Renew the certificate and check the error if that fails.",
    page: "certificates"
  },
  {
    code: "untrusted_forwarder",
    tone: "warn",
    label: "Visitor address unknown",
    why: "Requests come through another proxy. Address and country limits see that proxy instead of the visitor.",
    fix: "Add the address of the proxy to TRUSTED_PROXY_CIDRS."
  },
  {
    code: "service_is_public",
    tone: "warn",
    label: "Open to everyone",
    why: "Anyone who knows the address can use this service.",
    fix: "Require an account if that is not intended."
  },
  {
    code: "http_not_redirecting_https",
    tone: "warn",
    label: "No redirect to HTTPS",
    why: "Visitors who open the address with http:// stay on an unencrypted connection.",
    fix: "Turn on the redirect to HTTPS in the settings.",
    page: "settings"
  },
  {
    code: "hsts_missing",
    tone: "off",
    label: "No HSTS header",
    why: "Browsers may try an unencrypted connection first.",
    fix: "Let the app send the header Strict-Transport-Security."
  },
  {
    code: "csp_missing",
    tone: "off",
    label: "No content security policy",
    why: "The app does not limit where its scripts may come from.",
    fix: "Turn on the policy in the app if it has one."
  },
  {
    code: "x_frame_options_missing",
    tone: "off",
    label: "Can be embedded in other sites",
    why: "Another site could show the app in a frame and trick visitors into clicking.",
    fix: "Let the app send the header X-Frame-Options with the value SAMEORIGIN."
  }
];

const HEADERS = new Set(["hsts_missing", "csp_missing", "x_frame_options_missing"]);

/** Whether the page itself was fetched. Without an answer nothing is known about its headers. */
export function pageAnswered(report: ExposureReport) {
  return !report.findings.includes("https_unreachable");
}

/** The findings of a report, worst first. */
export function findingsOf(report: ExposureReport): Finding[] {
  const answered = pageAnswered(report);
  const codes = report.findings.filter((code) => answered || !HEADERS.has(code));
  const unknown = codes
    .filter((code) => !known.some((entry) => entry.code === code))
    .map((code): Finding => ({ code, tone: "warn", label: code.replaceAll("_", " "), why: "", fix: "" }));
  return [...known.filter((entry) => codes.includes(entry.code)), ...unknown];
}

export function resultOf(findings: Finding[]): { tone: Tone; label: string } {
  if (findings.some((entry) => entry.tone === "bad")) return { tone: "bad", label: "Problems" };
  if (findings.some((entry) => entry.tone === "warn")) return { tone: "warn", label: "Could be safer" };
  return { tone: "ok", label: "Good" };
}
