import type { ApiErrorPayload } from "@/lib/types";

const API_BASE_URL = process.env.NEXT_PUBLIC_API_BASE_URL?.replace(/\/$/, "") || "";

let authToken: string | null = null;
let unauthorizedHandler: (() => void) | null = null;

function getCookie(name: string) {
  if (typeof document === "undefined") {
    return null;
  }
  const prefix = `${name}=`;
  for (const item of document.cookie.split(";")) {
    const trimmed = item.trim();
    if (trimmed.startsWith(prefix)) {
      return decodeURIComponent(trimmed.slice(prefix.length));
    }
  }
  return null;
}

export function setApiToken(token: string | null) {
  authToken = token;
}

export function setUnauthorizedHandler(handler: (() => void) | null) {
  unauthorizedHandler = handler;
}

export function getApiBaseUrl() {
  return API_BASE_URL;
}

export function buildApiUrl(path: string) {
  if (!path.startsWith("/")) {
    path = `/${path}`;
  }
  return API_BASE_URL ? `${API_BASE_URL}${path}` : path;
}

export class ApiError extends Error {
  status: number;
  code?: string;

  constructor(message: string, status: number, code?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

async function apiError(response: Response) {
  let payload: ApiErrorPayload | undefined;
  try {
    payload = (await response.json()) as ApiErrorPayload;
  } catch {
    payload = undefined;
  }
  return new ApiError(
    payload?.error?.message || `Request failed with status ${response.status}`,
    response.status,
    payload?.error?.code
  );
}

async function sendOnce(path: string, init: RequestInit, withToken: boolean, csrfToken: string | null) {
  const headers = new Headers(init.headers);
  if (!headers.has("Content-Type") && init.body) {
    headers.set("Content-Type", "application/json");
  }
  if (withToken && authToken) {
    headers.set("Authorization", `Bearer ${authToken}`);
  }
  if (csrfToken) {
    headers.set("X-CSRF-Token", csrfToken);
  }
  const response = await fetch(buildApiUrl(path), { ...init, headers, cache: "no-store", credentials: "include" });
  return response.ok ? response : apiError(response);
}

/** The CSRF cookie can run out in an open tab, the refusal brings a new one. */
async function send(path: string, init: RequestInit, withToken: boolean): Promise<Response | ApiError> {
  const writes = !["GET", "HEAD", "OPTIONS"].includes((init.method || "GET").toUpperCase());
  const csrfToken = writes ? getCookie("portlyn_csrf") : null;
  const result = await sendOnce(path, init, withToken, csrfToken);
  const renewed = result instanceof ApiError && result.code === "csrf_failed" ? getCookie("portlyn_csrf") : null;
  return renewed && renewed !== csrfToken ? sendOnce(path, init, withToken, renewed) : result;
}

let renewal: Promise<boolean> | null = null;
let renewals = 0;

/** False when the session is over. Requests that arrive meanwhile wait for the same renewal. */
function renewSession() {
  renewal ??= send("/api/v1/auth/refresh", { method: "POST" }, false)
    .then(async (result) => {
      if (result instanceof ApiError) {
        if (result.status === 401) {
          return false;
        }
        throw result;
      }
      const body = (await result.json()) as { token?: string };
      authToken = body.token || null;
      renewals += 1;
      return true;
    })
    .finally(() => {
      renewal = null;
    });
  return renewal;
}

export async function apiFetch<T>(
  path: string,
  init: RequestInit = {},
  options: { auth?: boolean; handleUnauthorized?: boolean } = { auth: true, handleUnauthorized: true }
): Promise<T> {
  const withToken = options.auth !== false;
  const before = renewals;
  let result = await send(path, init, withToken);

  if (withToken && result instanceof ApiError && result.code === "unauthorized" && (renewals !== before || (await renewSession()))) {
    result = await send(path, init, withToken);
  }
  if (result instanceof ApiError) {
    if (result.status === 401 && options.handleUnauthorized !== false) {
      unauthorizedHandler?.();
    }
    throw result;
  }
  return result.status === 204 ? (undefined as T) : ((await result.json()) as T);
}
