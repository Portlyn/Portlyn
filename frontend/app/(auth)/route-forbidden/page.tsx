"use client";

import { useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { AskForAccess } from "@/components/auth/ask-for-access";
import { AuthFrame } from "@/components/auth/frame";
import { routeLoginPath } from "@/components/auth/route-target";
import { SwitchAccount } from "@/components/auth/switch-account";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { useRouteService } from "@/components/auth/use-route-service";
import { useAuth } from "@/components/providers";
import { AppIcon } from "@/components/ui/app-icon";
import { ExternalButton, LinkButton } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { Notice } from "@/components/ui/notice";
import { ownText } from "@/lib/auth-ui";
import { useT } from "@/lib/language";
import { sanitizeReturnTo } from "@/lib/safe-redirect";

function RouteForbiddenContent() {
  const t = useT();
  const params = useSearchParams();
  const serviceId = params.get("serviceId") || "";
  const { user, isLoading } = useAuth();
  const config = useAuthConfig();
  const { service, error } = useRouteService(serviceId);

  if (!config || isLoading || (!service && !error)) {
    return <LoadingPage />;
  }
  const { ui } = config;
  const returnTo = sanitizeReturnTo(params.get("returnTo"), service?.domain_name);
  const notes = [ownText(ui, "forbidden_subtitle", ""), user ? t("service.signedInAs", { email: user.email }) : ""].filter(Boolean);

  return (
    <AuthFrame
      ui={ui}
      icon={service ? <AppIcon hints={[service.name, service.domain_name]} large /> : undefined}
      branded
      title={ownText(ui, "forbidden_title", service ? t("service.noAccessTo", { service: service.name }) : t("service.noAccess"))}
      note={notes.length > 0 ? notes.map((line) => <div key={line}>{line}</div>) : null}
    >
      {error ? <Notice>{error}</Notice> : null}
      {service && user ? <AskForAccess serviceID={service.id} /> : null}
      {service && user ? <SwitchAccount serviceId={service.id} returnTo={returnTo} variant="default" /> : null}
      {service && !user ? (
        <LinkButton href={routeLoginPath(service.id, returnTo)} variant="primary" wide>
          {t("signIn.button")}
        </LinkButton>
      ) : null}
      {returnTo ? (
        <ExternalButton href={returnTo} target="_self" wide>
          {ownText(ui, "forbidden_retry_label", t("action.retry"))}
        </ExternalButton>
      ) : null}
    </AuthFrame>
  );
}

export default function RouteForbiddenPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <RouteForbiddenContent />
    </Suspense>
  );
}
