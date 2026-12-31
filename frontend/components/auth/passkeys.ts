import { apiFetch } from "@/lib/api";
import { beginPasskeyLogin, finishPasskeyLogin } from "@/lib/auth";
import { acceptWithPasskey, beginInvitationPasskey } from "@/lib/people";
import { decodeCreationOptions, decodeRequestOptions, encodeAssertionResponse, encodeAttestationResponse } from "@/lib/webauthn";

export function passkeysSupported() {
  return typeof window !== "undefined" && Boolean(window.PublicKeyCredential);
}

function requireSupport() {
  if (!passkeysSupported()) {
    throw new Error("This browser does not support passkeys here. They need HTTPS.");
  }
}

export async function signInWithPasskey(email: string) {
  requireSupport();
  const begin = await beginPasskeyLogin(email);
  const publicKey = decodeRequestOptions(begin.options);
  const assertion = (await navigator.credentials.get({ publicKey })) as PublicKeyCredential | null;
  if (!assertion) {
    throw new Error("The passkey prompt was closed.");
  }
  return finishPasskeyLogin(begin.session_id, encodeAssertionResponse(assertion));
}

export async function registerPasskey(label: string) {
  requireSupport();
  const begin = await apiFetch<{ options: unknown; session_id: string }>("/api/v1/me/passkeys/begin-registration", { method: "POST" });
  const publicKey = decodeCreationOptions(begin.options);
  const credential = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential | null;
  if (!credential) {
    throw new Error("The passkey prompt was closed.");
  }
  const query = new URLSearchParams({ session_id: begin.session_id });
  if (label.trim()) {
    query.set("label", label.trim());
  }
  await apiFetch(`/api/v1/me/passkeys/finish-registration?${query.toString()}`, {
    method: "POST",
    body: JSON.stringify(encodeAttestationResponse(credential))
  });
}

/** Creates the passkey first and the account with it, so nobody is left without a way in. */
export async function createInvitationPasskey(person: Parameters<typeof beginInvitationPasskey>[0]) {
  requireSupport();
  const begin = await beginInvitationPasskey(person);
  const publicKey = decodeCreationOptions(begin.options);
  const credential = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential | null;
  if (!credential) {
    throw new Error("The passkey prompt was closed.");
  }
  return acceptWithPasskey(person, begin.session_id, encodeAttestationResponse(credential));
}
