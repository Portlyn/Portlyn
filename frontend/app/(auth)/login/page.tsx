"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect } from "react";

import { landingPath, sanitizeNextPath } from "@/components/auth/next-path";
import { SignIn } from "@/components/auth/sign-in";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { useAuth } from "@/components/providers";
import { LoadingPage } from "@/components/ui/empty";
import { ownText, ssoLabel } from "@/lib/auth-ui";
import { useT } from "@/lib/language";

function LoginContent() {
  const t = useT();
  const { user, isLoading } = useAuth();
  const router = useRouter();
  const next = useSearchParams().get("next");
  const config = useAuthConfig();

  useEffect(() => {
    if (user) {
      router.replace(landingPath(next, user.role));
    }
  }, [next, router, user]);

  if (!config || isLoading || user) {
    return <LoadingPage />;
  }
  return (
    <SignIn
      look={{ ui: config.ui }}
      config={config}
      title={ownText(config.ui, "login_title", t("signIn.title"))}
      note={ownText(config.ui, "login_subtitle", "")}
      submitLabel={ownText(config.ui, "login_password_label", t("signIn.button"))}
      ssoLabel={ssoLabel(config, "login_oidc_label")}
      ssoNext={sanitizeNextPath(next) ?? "/"}
      onSignedIn={(signedIn) => window.location.assign(landingPath(next, signedIn.role))}
    />
  );
}

export default function LoginPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <LoginContent />
    </Suspense>
  );
}
