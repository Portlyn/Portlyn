import { ApiError } from "@/lib/api";
import { hasText, speaksEnglish, t, type TextKey } from "@/lib/language";

/** Codes that mean the same to the person in front of the page. All others have a text of their own. */
const sameAs: Record<string, TextKey> = {
  invalid_mfa_code: "error.invalid_code",
  invalid_otp: "error.invalid_code",
  otp_used: "error.invalid_code",
  code_used: "error.invalid_code",
  email_domain_not_allowed: "error.invalid_code",
  otp_expired: "error.code_expired",
  invalid_email: "signIn.invalidEmail",
  invalid_password: "password.length"
};

const ssoTexts: Record<string, TextKey> = {
  email_domain_not_allowed: "sso.domainRefused",
  email_not_verified: "sso.emailUnverified",
  no_account: "sso.noAccount",
  no_email: "sso.noEmail",
  oidc_link_denied: "sso.accountExists",
  invitation_open: "sso.invited",
  identity_taken: "sso.identityTaken",
  awaiting_approval: "sso.awaitingApproval",
  oidc_disabled: "sso.wayOff",
  oidc_state_rejected: "sso.tookLong",
  oidc_failed: "sso.notConfirmed",
  provider_unreachable: "sso.noAnswer",
  sign_in_failed: "sso.notCompleted",
  incomplete_answer: "sso.incomplete",
  provider_refused: "sso.providerSaid"
};

/** The same codes mean something else when they come from a sign-in through a provider. */
export function ssoMessage(err: unknown) {
  const known = err instanceof ApiError ? ssoTexts[err.code ?? ""] : undefined;
  if (known) {
    return t(known, { page: t("account.title"), reason: (err as ApiError).message });
  }
  return authMessage(err, t("sso.notCompleted"));
}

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
const dependsOnAddress = new Set(["email_domain_not_allowed", "smtp_delivery_failed"]);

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
