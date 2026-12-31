"use client";

import { useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { RouteAccount } from "@/components/auth/route-account";
import { RouteEmail } from "@/components/auth/route-email";
import { RoutePin } from "@/components/auth/route-pin";
import { serviceAddress, withFragment } from "@/components/auth/route-target";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { useRouteService } from "@/components/auth/use-route-service";
import { useAuth } from "@/components/providers";
import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { Notice } from "@/components/ui/notice";
import { ownText } from "@/lib/auth-ui";
import { useT } from "@/lib/language";

function RouteLoginContent() {
  const t = useT();
  const params = useSearchParams();
  const serviceId = params.get("serviceId") || "";
  const returnTo = withFragment(params.get("returnTo"), window.location.hash);
  const { isLoading } = useAuth();
  const config = useAuthConfig();
  const { service, error, load } = useRouteService(serviceId);

  if (!config || (!service && !error)) {
    return <LoadingPage />;
  }
  const { ui } = config;
  if (!service) {
    return (
      <AuthFrame ui={ui} title={ownText(ui, "route_login_title", t("service.pageFailed"))}>
        <Notice>{error}</Notice>
        {serviceId ? (
          <Button wide onClick={load}>
            {t("action.retry")}
          </Button>
        ) : null}
      </AuthFrame>
    );
  }

  const method = service.access_method;
  const account = method === "session" || method === "oidc_only";
  if (account && isLoading) {
    return <LoadingPage />;
  }
  const ownTitle = ownText(ui, "route_login_title", "");
  const address = serviceAddress(service);
  const view = {
    look: { ui, icon: <AppIcon hints={[service.name, service.domain_name]} large />, branded: true },
    service,
    returnTo,
    title: ownTitle || (account ? t("service.signInTo", { service: service.name }) : service.name),
    note: ownText(ui, "route_login_subtitle", "") || (ownTitle ? `${service.name}, ${address}` : address),
    message: service.access_message ? <Notice tone="plain">{service.access_message}</Notice> : null
  };
  if (method === "pin") {
    return <RoutePin {...view} />;
  }
  if (method === "email_code") {
    return <RouteEmail {...view} />;
  }
  return <RouteAccount {...view} config={config} />;
}

export default function RouteLoginPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <RouteLoginContent />
    </Suspense>
  );
}
