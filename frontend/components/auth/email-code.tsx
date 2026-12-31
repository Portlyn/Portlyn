"use client";

import { useState } from "react";

import { CodeForm } from "@/components/auth/code-form";
import { AuthFrame, type FrameLook, Links } from "@/components/auth/frame";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { toast } from "@/components/ui/toast";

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
  const { busy, error, run } = useSubmit();
  const [shownCode, setShownCode] = useState(sentCode);

  const again = async () => {
    if (await run("request", async () => setShownCode(await request()), "The code could not be requested.")) {
      toast.success("Requested again");
    }
  };

  return (
    <AuthFrame {...look} title="Check your email" note={`If ${email} has access, a code is on its way.`}>
      {shownCode ? <Notice tone="plain">Development code: {shownCode}</Notice> : null}
      <CodeForm
        length={8}
        letters
        label="Code"
        submitLabel={submitLabel}
        busy={busy === "verify"}
        error={error}
        onSubmit={(code) => run("verify", () => verify(code), "The code could not be checked.")}
      >
        <Links>
          <Button variant="link" onClick={() => void again()} disabled={busy !== null}>
            Send again
          </Button>
          <Button variant="link" onClick={onBack}>
            Change address
          </Button>
        </Links>
      </CodeForm>
    </AuthFrame>
  );
}
