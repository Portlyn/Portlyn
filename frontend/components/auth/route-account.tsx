"use client";

import { useEffect, useState } from "react";

import { AskForAccess } from "@/components/auth/ask-for-access";
import { AuthFrame, Spinner } from "@/components/auth/frame";
import { authMessage } from "@/components/auth/messages";
import { ProviderButtons } from "@/components/auth/provider-buttons";
import type { RouteViewProps } from "@/components/auth/route-pin";
import { bridgeSessionToTarget, routeLoginPath } from "@/components/auth/route-target";
import { SignIn } from "@/components/auth/sign-in";
import { SwitchAccount } from "@/components/auth/switch-account";
import { useSubmit } from "@/components/auth/use-submit";
import { useAuth } from "@/components/providers";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { ApiError } from "@/lib/api";
import { ownText } from "@/lib/auth-ui";
import { useT } from "@/lib/language";
import type { AuthConfigResponse, User } from "@/lib/types";

/** Services that need a Portlyn account. Whoever is signed in is taken to the service right away. */
export function RouteAccount({ config, ...view }: RouteViewProps & { config: AuthConfigResponse }) {
  const t = useT();
  const { look, service, returnTo, title, note, message } = view;
  const { isAuthenticated, user } = useAuth();
  const [isBridging, setIsBridging] = useState(false);
  const [bridgeFailedFor, setBridgeFailedFor] = useState<User | null | undefined>(undefined);
  const [failure, setFailure] = useState<{ message: string; noAccess: boolean } | null>(null);
  const continuePath = routeLoginPath(service.id, returnTo, true);
  const ready = isAuthenticated && (service.access_method === "session" || service.providers?.some((provider) => provider.id === user?.sign_in_provider_id));

  useEffect(() => {
    if (!ready || isBridging || bridgeFailedFor === user) {
      return;
    }
    setIsBridging(true);
    setFailure(null);
    bridgeSessionToTarget(service, returnTo).catch((err) => {
      setFailure({
        message: authMessage(err, t("service.openFailed")),
        noAccess: err instanceof ApiError && err.code === "forbidden"
      });
      setBridgeFailedFor(user);
      setIsBridging(false);
    });
  }, [bridgeFailedFor, isBridging, ready, returnTo, service, t, user]);

  if (ready && failure) {
    const problem = failure.noAccess
      ? ownText(config.ui, "forbidden_title", t("service.noAccessTo", { service: service.name }))
      : t("service.openFailedNamed", { service: service.name });
    return (
      <AuthFrame {...look} title={problem} note={t("service.signedInAs", { email: user?.email ?? "" })}>
        {failure.noAccess ? <AskForAccess serviceID={service.id} /> : <Notice>{failure.message}</Notice>}
        <SwitchAccount serviceId={service.id} returnTo={returnTo} variant={failure.noAccess ? "default" : "primary"} />
        <Button wide onClick={() => setBridgeFailedFor(undefined)}>
          {t("action.retry")}
        </Button>
      </AuthFrame>
    );
  }
  if (ready) {
    return (
      <AuthFrame {...look} title={t("service.opening", { service: service.name })} note={note}>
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
      submitLabel={ownText(config.ui, "route_continue_label", ownText(config.ui, "login_password_label", t("signIn.button")))}
      ssoLabel="route_oidc_label"
      ssoNext={continuePath}
      onSignedIn={() => window.location.assign(continuePath)}
    />
  );
}

function RouteSSO({ look, service, title, note, message, config, next }: RouteViewProps & { config: AuthConfigResponse; next: string }) {
  const t = useT();
  const { busy, error, run } = useSubmit();
  return (
    <AuthFrame {...look} title={title} note={note}>
      {message}
      {error ? <Notice>{error}</Notice> : null}
      {service.providers?.length ? (
        <ProviderButtons providers={service.providers} ui={config.ui} label="route_oidc_label" next={next} primary busy={busy} run={run} />
      ) : (
        <Notice>{t("sso.off")}</Notice>
      )}
    </AuthFrame>
  );
}
