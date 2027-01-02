import { apiFetch, setApiToken } from "@/lib/api";
import { type ProviderAnswer, type ProviderSignOut, visitProvider } from "@/lib/sign-in-providers";
import type { Language } from "@/lib/language";
import type { AuthConfigResponse, LoginResponse, MFASetup, MFAStatus, RouteAuthService, User } from "@/lib/types";

function completeLogin(response: LoginResponse) {
  setApiToken(response.token || null);
}

export async function login(email: string, password: string) {
  const response = await apiFetch<LoginResponse>(
    "/api/v1/auth/login",
    {
      method: "POST",
      body: JSON.stringify({ email, password })
    },
    { auth: false, handleUnauthorized: false }
  );

  completeLogin(response);
  return response;
}

export async function requestOTP(email: string) {
  return apiFetch<{ expires_at?: string; token?: string; message?: string }>(
    "/api/v1/auth/request-otp",
    {
      method: "POST",
      body: JSON.stringify({ email })
    },
    { auth: false, handleUnauthorized: false }
  );
}

export async function verifyOTP(email: string, token: string) {
  const response = await apiFetch<LoginResponse>(
    "/api/v1/auth/verify-otp",
    {
      method: "POST",
      body: JSON.stringify({ email, token })
    },
    { auth: false, handleUnauthorized: false }
  );
  completeLogin(response);
  return response;
}

export async function getAuthConfig() {
  return apiFetch<AuthConfigResponse>("/api/v1/auth/config", undefined, { auth: false });
}

export async function startProviderLogin(provider: number, next = "/services") {
  const query = new URLSearchParams({ provider: String(provider), next });
  await visitProvider(() => apiFetch<{ url: string }>(`/api/v1/auth/oidc/start?${query}`, undefined, { auth: false, handleUnauthorized: false }));
}

export async function finishProviderLogin(code: string, state: string) {
  const query = new URLSearchParams({ code, state });
  const response = await apiFetch<ProviderAnswer>(`/api/v1/auth/oidc/callback?${query}`, undefined, { handleUnauthorized: false });
  if ("user" in response) {
    completeLogin(response);
  }
  return response;
}

export async function getCurrentUser() {
  return apiFetch<User>("/api/v1/me", undefined, { handleUnauthorized: false });
}

export function saveLanguage(language: Language) {
  return apiFetch<void>("/api/v1/me/language", { method: "PUT", body: JSON.stringify({ language }) });
}

export async function completeAccountSetup(email: string, password: string) {
  return apiFetch<User>("/api/v1/me/account-setup", {
    method: "POST",
    body: JSON.stringify({ email, password })
  });
}

export async function dismissBootstrap() {
  return apiFetch<{ bootstrap_dismissed: boolean }>("/api/v1/me/bootstrap/dismiss", {
    method: "POST"
  });
}

export async function logoutRequest() {
  try {
    const { provider } = await apiFetch<{ provider: ProviderSignOut | null }>("/api/v1/auth/logout", {
      method: "POST",
      signal: AbortSignal.timeout(5000)
    });
    return provider;
  } catch (err) {
    if (typeof console !== "undefined") {
      console.warn("logout request failed; local session cleared but server session may persist", err);
    }
  }
}

export function logout() {
  setApiToken(null);
}

export async function verifyMFA(mfaToken: string, code: string) {
  const response = await apiFetch<LoginResponse>(
    "/api/v1/auth/verify-mfa",
    {
      method: "POST",
      body: JSON.stringify({ mfa_token: mfaToken, code })
    },
    { auth: false, handleUnauthorized: false }
  );
  completeLogin(response);
  return response;
}

export async function getMyMFAStatus() {
  return apiFetch<MFAStatus>("/api/v1/me/mfa");
}

export async function beginMFASetup() {
  return apiFetch<MFASetup>("/api/v1/me/mfa/setup", { method: "POST" });
}

export async function enableMFA(code: string) {
  return apiFetch<MFAStatus>(
    "/api/v1/me/mfa/enable",
    {
      method: "POST",
      body: JSON.stringify({ code })
    },
    { handleUnauthorized: false }
  );
}

export async function disableMFA(code: string) {
  return apiFetch<MFAStatus>(
    "/api/v1/me/mfa/disable",
    {
      method: "POST",
      body: JSON.stringify({ code })
    },
    { handleUnauthorized: false }
  );
}

export async function regenerateRecoveryCodes(code: string) {
  return apiFetch<{ recovery_codes: string[] }>(
    "/api/v1/me/mfa/recovery-codes",
    {
      method: "POST",
      body: JSON.stringify({ code })
    },
    { handleUnauthorized: false }
  );
}

export async function getRouteAuthService(serviceId: string | number) {
  return apiFetch<RouteAuthService>(`/api/v1/route-auth/service/${serviceId}`, undefined, { auth: false, handleUnauthorized: false });
}

export async function verifyRoutePIN(serviceId: number, pin: string, returnTo?: string) {
  const query = returnTo ? `?returnTo=${encodeURIComponent(returnTo)}` : "";
  return apiFetch<{ ok: boolean; bridge_url?: string }>(
    `/api/v1/route-auth/pin${query}`,
    {
      method: "POST",
      body: JSON.stringify({ service_id: serviceId, pin })
    },
    { auth: false, handleUnauthorized: false }
  );
}

export async function requestRouteEmailCode(serviceId: number, email: string) {
  return apiFetch<{ expires_at: string; code?: string }>(
    "/api/v1/route-auth/request-email-code",
    {
      method: "POST",
      body: JSON.stringify({ service_id: serviceId, email })
    },
    { auth: false, handleUnauthorized: false }
  );
}

export async function verifyRouteEmailCode(serviceId: number, email: string, code: string, returnTo?: string) {
  const query = returnTo ? `?returnTo=${encodeURIComponent(returnTo)}` : "";
  return apiFetch<{ ok: boolean; bridge_url?: string }>(
    `/api/v1/route-auth/verify-email-code${query}`,
    {
      method: "POST",
      body: JSON.stringify({ service_id: serviceId, email, code })
    },
    { auth: false, handleUnauthorized: false }
  );
}

export async function createSessionBridgeToken(host: string) {
  return apiFetch<{ token: string }>(
    "/api/v1/route-auth/session-bridge-token",
    {
      method: "POST",
      body: JSON.stringify({ host })
    }
  );
}

export async function beginPasskeyLogin(email: string) {
  return apiFetch<{ options: unknown; session_id: string; expires_at: string }>(
    "/api/v1/auth/passkey/begin-login",
    {
      method: "POST",
      body: JSON.stringify({ email })
    },
    { auth: false, handleUnauthorized: false }
  );
}

export async function finishPasskeyLogin(sessionId: string, assertion: unknown) {
  const response = await apiFetch<LoginResponse>(
    `/api/v1/auth/passkey/finish-login?session_id=${encodeURIComponent(sessionId)}`,
    {
      method: "POST",
      body: JSON.stringify(assertion)
    },
    { auth: false, handleUnauthorized: false }
  );
  completeLogin(response);
  return response;
}

export async function changeOwnPassword(currentPassword: string, newPassword: string) {
  return apiFetch<{ ok: boolean }>("/api/v1/me/password", {
    method: "POST",
    body: JSON.stringify({ current_password: currentPassword, new_password: newPassword })
  });
}
