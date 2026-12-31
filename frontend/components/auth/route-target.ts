import { createSessionBridgeToken } from "@/lib/auth";
import { sanitizeReturnTo } from "@/lib/safe-redirect";
import { hostMatches, isWildcardHost, serviceOrigin } from "@/lib/service-host";
import type { RouteAuthService } from "@/lib/types";

export function buildReturnTarget(service: RouteAuthService | null, returnTo: string | null): URL | null {
  if (!service || typeof window === "undefined") {
    return null;
  }
  const serviceHost = (service.domain_name || "").trim().toLowerCase();
  if (!serviceHost) {
    return null;
  }
  const safeReturnTo = sanitizeReturnTo(returnTo, serviceHost);
  let target: URL;
  try {
    if (isWildcardHost(serviceHost)) {
      if (!safeReturnTo || safeReturnTo.startsWith("/")) {
        return null;
      }
      target = new URL(safeReturnTo);
    } else {
      target = new URL(safeReturnTo ?? (service.path || "/"), serviceOrigin(serviceHost));
    }
  } catch {
    return null;
  }
  if (!hostMatches(serviceHost, target.hostname)) {
    return null;
  }
  if (target.protocol !== "http:" && target.protocol !== "https:") {
    return null;
  }
  if (window.location.protocol === "https:") {
    target.protocol = "https:";
  }
  return target;
}

export function requireReturnTarget(service: RouteAuthService, returnTo: string | null): URL {
  const target = buildReturnTarget(service, returnTo);
  if (!target) {
    throw new Error("This link is incomplete. Open the address of the service again.");
  }
  return target;
}

/** The proxy never sees the part after "#", the browser carries it over to the sign-in page. */
export function withFragment(returnTo: string | null, fragment: string) {
  return returnTo && fragment.length > 1 && !returnTo.includes("#") ? returnTo + fragment : returnTo;
}

export function routeLoginPath(serviceId: string | number, returnTo: string | null, signedIn?: boolean) {
  const params = new URLSearchParams({ serviceId: String(serviceId) });
  if (signedIn) {
    params.set("continue", "1");
  }
  if (returnTo) {
    params.set("returnTo", returnTo);
  }
  return `/route-login?${params.toString()}`;
}

/** Takes the session over to the host of the service, which has its own cookies. */
export async function bridgeSessionToTarget(service: RouteAuthService, returnTo: string | null) {
  const target = requireReturnTarget(service, returnTo);
  const returnTarget = target.toString();
  const response = await createSessionBridgeToken(target.hostname);
  target.pathname = "/_portlyn/session-bridge";
  target.search = new URLSearchParams({
    token: response.token,
    returnTo: returnTarget
  }).toString();
  target.hash = "";
  window.location.assign(target.toString());
}

/** Host and path as people know them from the address bar. */
export function serviceAddress(service: RouteAuthService) {
  return `${service.domain_name}${service.path && service.path !== "/" ? service.path : ""}`;
}
