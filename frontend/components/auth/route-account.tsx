"use client";

import { useEffect, useState } from "react";

import { AskForAccess } from "@/components/auth/ask-for-access";
import { AuthFrame, Spinner } from "@/components/auth/frame";
import { authMessage } from "@/components/auth/messages";
import type { RouteViewProps } from "@/components/auth/route-pin";
import { bridgeSessionToTarget, routeLoginPath } from "@/components/auth/route-target";
import { SignIn } from "@/components/auth/sign-in";
import { SwitchAccount } from "@/components/auth/switch-account";
import { useSubmit } from "@/components/auth/use-submit";
import { useAuth } from "@/components/providers";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { ApiError } from "@/lib/api";
import { startOIDCLogin } from "@/lib/auth";
import { ownText, ssoLabel } from "@/lib/auth-ui";
import type { AuthConfigResponse, User } from "@/lib/types";

/** Services that need a Portlyn account. Whoever is signed in is taken to the service right away. */
export function RouteAccount({ config, ...view }: RouteViewProps & { config: AuthConfigResponse }) {
  const { look, service, returnTo, title, note, message } = view;
  const { isAuthenticated, user } = useAuth();
  const [isBridging, setIsBridging] = useState(false);
  const [bridgeFailedFor, setBridgeFailedFor] = useState<User | null | undefined>(undefined);
  const [failure, setFailure] = useState<{ message: string; noAccess: boolean } | null>(null);
  const continuePath = routeLoginPath(service.id, returnTo, true);
  const ready = isAuthenticated && (service.access_method === "session" || user?.auth_provider === "oidc");

  useEffect(() => {
    if (!ready || isBridging || bridgeFailedFor === user) {
      return;
    }
    setIsBridging(true);
    setFailure(null);
    bridgeSessionToTarget(service, returnTo).catch((err) => {
      setFailure({
        message: authMessage(err, "The service could not be opened."),
        noAccess: err instanceof ApiError && err.code === "forbidden"
      });
      setBridgeFailedFor(user);
      setIsBridging(false);
    });
  }, [bridgeFailedFor, isBridging, ready, returnTo, service, user]);

  if (ready && failure) {
    const problem = failure.noAccess
      ? ownText(config.ui, "forbidden_title", `You do not have access to ${service.name}`)
      : `${service.name} could not be opened`;
    return (
      <AuthFrame {...look} title={problem} note={`Signed in as ${user?.email}`}>
        {failure.noAccess ? <AskForAccess serviceID={service.id} /> : <Notice>{failure.message}</Notice>}
        <SwitchAccount serviceId={service.id} returnTo={returnTo} variant={failure.noAccess ? "default" : "primary"} />
        <Button wide onClick={() => setBridgeFailedFor(undefined)}>
          Try again
        </Button>
      </AuthFrame>
    );
  }
  if (ready) {
    return (
      <AuthFrame {...look} title={`Opening ${service.name}`} note={note}>
        <Spinner />
      </AuthFrame>
    );
  }
  if (service.access_method === "oidc_only") {
    return <RouteSSO {...view} config={config} next={continuePath} />;
  }
  return (
    <SignIn
      look={look}
      config={config}
      title={title}
      note={note}
      message={message}
      submitLabel={ownText(config.ui, "route_continue_label", ownText(config.ui, "login_password_label", "Sign in"))}
      ssoLabel={ssoLabel(config, "route_oidc_label")}
      ssoNext={continuePath}
      onSignedIn={() => window.location.assign(continuePath)}
    />
  );
}

function RouteSSO({ look, title, note, message, config, next }: RouteViewProps & { config: AuthConfigResponse; next: string }) {
  const { busy, error, run } = useSubmit();
  return (
    <AuthFrame {...look} title={title} note={note}>
      {message}
      {error ? <Notice>{error}</Notice> : null}
      {config.oidc_enabled ? (
        <Button
          variant="primary"
          wide
          busy={busy !== null}
          onClick={() => void run("sso", () => startOIDCLogin(next), "Single sign-on could not be started.")}
        >
          {ssoLabel(config, "route_oidc_label")}
        </Button>
      ) : (
        <Notice>Single sign-on is turned off on this server.</Notice>
      )}
    </AuthFrame>
  );
}
