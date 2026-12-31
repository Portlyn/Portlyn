"use client";

import { useSearchParams } from "next/navigation";
import { Suspense, useCallback, useEffect, useRef, useState } from "react";

import { AuthFrame, Spinner } from "@/components/auth/frame";
import { authMessage } from "@/components/auth/messages";
import { landingPath } from "@/components/auth/next-path";
import { SecondFactor } from "@/components/auth/second-factor";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { LinkButton } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { Notice } from "@/components/ui/notice";
import { finishOIDCLogin } from "@/lib/auth";
import type { User } from "@/lib/types";

function CallbackContent() {
  const params = useSearchParams();
  const config = useAuthConfig();
  const started = useRef(false);
  const [factor, setFactor] = useState<{ token: string; next?: string } | null>(null);
  const [error, setError] = useState<string | null>(null);

  const enter = useCallback((user: User, next?: string) => window.location.replace(landingPath(next, user.role)), []);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    const code = params.get("code");
    const state = params.get("state");
    if (!code || !state) {
      setError("The answer of the sign-in provider is incomplete.");
      return;
    }
    finishOIDCLogin(code, state)
      .then((response) => {
        if (response.requires_mfa && response.mfa_token) {
          setFactor({ token: response.mfa_token, next: response.next });
        } else {
          enter(response.user, response.next);
        }
      })
      .catch((err) => setError(authMessage(err, "Single sign-on could not be completed.")));
  }, [enter, params]);

  if (!config) {
    return <LoadingPage />;
  }
  const look = { ui: config.ui };
  if (factor) {
    return <SecondFactor look={look} token={factor.token} onSignedIn={(user) => enter(user, factor.next)} />;
  }
  if (error) {
    return (
      <AuthFrame {...look} title="Sign-in failed">
        <Notice>{error}</Notice>
        <LinkButton href="/login" variant="primary" wide>
          Back to sign in
        </LinkButton>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame {...look} title="Signing you in">
      <Spinner />
    </AuthFrame>
  );
}

export default function OIDCCallbackPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <CallbackContent />
    </Suspense>
  );
}
