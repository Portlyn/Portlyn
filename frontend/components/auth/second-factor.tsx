"use client";

import { useState } from "react";

import { CodeForm } from "@/components/auth/code-form";
import { AuthFrame, type FrameLook, Links } from "@/components/auth/frame";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Form, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { verifyMFA } from "@/lib/auth";
import { useT } from "@/lib/language";
import type { User } from "@/lib/types";

export function SecondFactor({ look, token, onSignedIn }: { look: FrameLook; token: string; onSignedIn: (user: User) => void }) {
  const t = useT();
  const { busy, error, setError, run } = useSubmit();
  const [recovery, setRecovery] = useState(false);
  const [code, setCode] = useState("");
  const verify = (value: string) =>
    run("verify", async () => onSignedIn((await verifyMFA(token, value)).user), t("code.checkFailed"));

  const change = (
    <Links>
      <Button
        variant="link"
        onClick={() => {
          setRecovery(!recovery);
          setCode("");
          setError(null);
        }}
      >
        {recovery ? t("factor.useApp") : t("factor.useRecovery")}
      </Button>
    </Links>
  );

  if (recovery) {
    return (
      <AuthFrame {...look} title={t("factor.recoveryTitle")}>
        <Form onSubmit={() => (code.trim() ? void verify(code.trim()) : setError(t("factor.enterRecovery")))}>
          <TextField label={t("factor.recoveryCode")} name="recovery-code" autoComplete="off" value={code} onChange={setCode} mono large autoFocus />
          {error ? <Notice>{error}</Notice> : null}
          <Button type="submit" variant="primary" wide busy={busy !== null}>
            {t("factor.verify")}
          </Button>
          {change}
        </Form>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame {...look} title={t("factor.title")} note={t("factor.note")}>
      <CodeForm length={6} label={t("code.label")} submitLabel={t("factor.verify")} busy={busy !== null} error={error} onSubmit={verify}>
        {change}
      </CodeForm>
    </AuthFrame>
  );
}
