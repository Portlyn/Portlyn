"use client";

import { useSearchParams } from "next/navigation";
import { Suspense, useCallback, useEffect, useRef, useState } from "react";

import { AuthFrame, Spinner } from "@/components/auth/frame";
import { ssoMessage } from "@/components/auth/messages";
import { landingPath } from "@/components/auth/next-path";
import { SecondFactor } from "@/components/auth/second-factor";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { LinkButton } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { Notice } from "@/components/ui/notice";
import { ApiError } from "@/lib/api";
import { finishProviderLogin } from "@/lib/auth";
import { useT } from "@/lib/language";
import { endTrip } from "@/lib/sign-in-providers";
import type { User } from "@/lib/types";

function CallbackContent() {
  const t = useT();
  const params = useSearchParams();
  const config = useAuthConfig();
  const started = useRef(false);
  const [factor, setFactor] = useState<{ token: string; next?: string } | null>(null);
  const [failure, setFailure] = useState<ApiError | null>(null);

  const enter = useCallback((user: User, next?: string) => window.location.replace(landingPath(next, user.role)), []);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    const code = params.get("code");
    const state = params.get("state");
    const fail = (code: string | undefined, message: string) => {
      const back = endTrip({ error: { code, message } });
      if (back) {
        window.location.replace(back);
      } else {
        setFailure(new ApiError(message, 0, code));
      }
    };
    if (!code || !state) {
      const reason = params.get("error_description") || params.get("error");
      fail(reason ? "provider_refused" : "incomplete_answer", reason ?? "");
      return;
    }
    finishProviderLogin(code, state)
      .then((answer) => {
        if (!("user" in answer)) {
          window.location.replace(endTrip("test" in answer ? { test: answer.test } : { connected: true }) ?? "/");
        } else if (answer.requires_mfa && answer.mfa_token) {
          setFactor({ token: answer.mfa_token, next: answer.next });
        } else {
          enter(answer.user, answer.next);
        }
      })
      .catch((err) => (err instanceof ApiError ? fail(err.code, err.message) : fail("sign_in_failed", "")));
  }, [enter, params]);

  if (!config) {
    return <LoadingPage />;
  }
  const look = { ui: config.ui };
  if (factor) {
    return <SecondFactor look={look} token={factor.token} onSignedIn={(user) => enter(user, factor.next)} />;
  }
  if (failure) {
    return (
      <AuthFrame {...look} title={t(failure.code === "awaiting_approval" ? "sso.awaitingTitle" : "sso.failed")}>
        <Notice>{ssoMessage(failure)}</Notice>
        <LinkButton href="/login" variant="primary" wide>
          {t("sso.back")}
        </LinkButton>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame {...look} title={t("sso.oneMoment")}>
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
