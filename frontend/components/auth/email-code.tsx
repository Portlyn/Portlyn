"use client";

import { useState } from "react";

import { CodeForm } from "@/components/auth/code-form";
import { AuthFrame, type FrameLook, Links } from "@/components/auth/frame";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { toast } from "@/components/ui/toast";
import { useT } from "@/lib/language";

/** Second step of signing in with a code by email. Must not tell whether the address has access. */
export function EmailCode({
  look,
  email,
  sentCode,
  submitLabel,
  request,
  verify,
  onBack
}: {
  look: FrameLook;
  email: string;
  /** Set by development servers that answer with the code. */
  sentCode?: string;
  submitLabel: string;
  request: () => Promise<string | undefined>;
  verify: (code: string) => Promise<unknown>;
  onBack: () => void;
}) {
  const t = useT();
  const { busy, error, run } = useSubmit();
  const [shownCode, setShownCode] = useState(sentCode);

  const again = async () => {
    if (await run("request", async () => setShownCode(await request()), t("code.requestFailed"))) {
      toast.success(t("code.requestedAgain"));
    }
  };

  return (
    <AuthFrame {...look} title={t("code.title")} note={t("code.note", { email })}>
      {shownCode ? <Notice tone="plain">{t("code.development", { code: shownCode })}</Notice> : null}
      <CodeForm
        length={8}
        letters
        label={t("code.label")}
        submitLabel={submitLabel}
        busy={busy === "verify"}
        error={error}
        onSubmit={(code) => run("verify", () => verify(code), t("code.checkFailed"))}
      >
        <Links>
          <Button variant="link" onClick={() => void again()} disabled={busy !== null}>
            {t("code.again")}
          </Button>
          <Button variant="link" onClick={onBack}>
            {t("code.changeAddress")}
          </Button>
        </Links>
      </CodeForm>
    </AuthFrame>
  );
}
