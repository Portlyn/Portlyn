import { ApiError } from "@/lib/api";

const badCode = "This code is not valid.";
const expired = "This code has expired.";

const messages: Record<string, string> = {
  unauthorized: "Your session has ended. Sign in again.",
  invalid_credentials: "Wrong email or password.",
  invalid_current_password: "The current password is wrong.",
  local_login_disabled: "Signing in with a password is turned off.",
  rate_limited: "Too many attempts. Try again in a few minutes.",
  inactive_user: "This account is turned off.",
  email_in_use: "This email is already in use.",
  invalid_mfa_code: badCode,
  invalid_mfa_token: "This took too long. Sign in again.",
  invalid_otp: badCode,
  invalid_code: badCode,
  otp_used: badCode,
  code_used: badCode,
  email_domain_not_allowed: badCode,
  otp_expired: expired,
  code_expired: expired,
  invalid_pin: "Wrong PIN.",
  smtp_not_configured: "This server cannot send emails.",
  otp_disabled: "Signing in with a code is turned off.",
  passkey_failed: "This passkey was not accepted.",
  invitation_over: "It was used already, has ended or was withdrawn. Ask for a new one.",
  not_requestable: "Access to this service cannot be requested.",
  too_many_access_requests: "Wait until your other requests are answered.",
  password_too_long: "Use a shorter password.",
  webauthn_unavailable: "Passkeys are not available on this server."
};

function sentence(text: string) {
  const start = text.charAt(0).toUpperCase() + text.slice(1);
  return /[.!?]$/.test(start) ? start : `${start}.`;
}

/** Turns errors of the API and of the browser into a sentence for the person in front of it. */
export function authMessage(err: unknown, fallback: string) {
  if (err instanceof ApiError) {
    return messages[err.code ?? ""] ?? sentence(err.message);
  }
  const name = (err as { name?: string } | null)?.name;
  if (name === "NotAllowedError" || name === "AbortError") {
    return "The passkey prompt was closed.";
  }
  if (name === "InvalidStateError") {
    return "This device already has a passkey for your account.";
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
