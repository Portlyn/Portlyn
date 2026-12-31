import { ApiError } from "@/lib/api";
import { hasText, speaksEnglish, t, type TextKey } from "@/lib/language";

/** Codes that mean the same to the person in front of the page. All others have a text of their own. */
const sameAs: Record<string, TextKey> = {
  invalid_mfa_code: "error.invalid_code",
  invalid_otp: "error.invalid_code",
  otp_used: "error.invalid_code",
  code_used: "error.invalid_code",
  otp_expired: "error.code_expired",
  oidc_disabled: "sso.off"
};

function sentence(text: string) {
  const start = text.charAt(0).toUpperCase() + text.slice(1);
  return /[.!?]$/.test(start) ? start : `${start}.`;
}

/** Turns errors of the API and of the browser into a sentence for the person in front of it. */
export function authMessage(err: unknown, fallback: string) {
  if (err instanceof ApiError) {
    const key = sameAs[err.code ?? ""] ?? `error.${err.code}`;
    if (hasText(key)) {
      return t(key);
    }
    return speaksEnglish() ? sentence(err.message) : fallback;
  }
  const name = (err as { name?: string } | null)?.name;
  if (name === "NotAllowedError" || name === "AbortError") {
    return t("passkey.closed");
  }
  if (name === "InvalidStateError") {
    return t("passkey.exists");
  }
  return err instanceof Error && name === "Error" && err.message ? sentence(err.message) : fallback;
}

/** Only known addresses get as far as these answers, so showing them would tell strangers who has access. */
const dependsOnAddress = new Set(["email_domain_not_allowed", "rate_limited", "smtp_delivery_failed"]);

/** Asks for a code by email. Resolves to the code itself only on development servers. */
export async function askForCode(request: () => Promise<{ code?: string; token?: string }>) {
  try {
    const response = await request();
    return response.code ?? response.token;
  } catch (err) {
    if (err instanceof ApiError && dependsOnAddress.has(err.code ?? "")) {
      return undefined;
    }
    throw err;
  }
}
