"use client";

import { useState } from "react";

import { CodeForm } from "@/components/auth/code-form";
import { AuthFrame, type FrameLook, Links } from "@/components/auth/frame";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Form, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { verifyMFA } from "@/lib/auth";
import type { User } from "@/lib/types";

export function SecondFactor({ look, token, onSignedIn }: { look: FrameLook; token: string; onSignedIn: (user: User) => void }) {
  const { busy, error, setError, run } = useSubmit();
  const [recovery, setRecovery] = useState(false);
  const [code, setCode] = useState("");
  const verify = (value: string) =>
    run("verify", async () => onSignedIn((await verifyMFA(token, value)).user), "The code could not be checked.");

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
        {recovery ? "Use the authenticator app" : "Use a recovery code"}
      </Button>
    </Links>
  );

  if (recovery) {
    return (
      <AuthFrame {...look} title="Enter a recovery code">
        <Form onSubmit={() => (code.trim() ? void verify(code.trim()) : setError("Enter one of your recovery codes."))}>
          <TextField label="Recovery code" name="recovery-code" autoComplete="off" value={code} onChange={setCode} mono large autoFocus />
          {error ? <Notice>{error}</Notice> : null}
          <Button type="submit" variant="primary" wide busy={busy !== null}>
            Verify
          </Button>
          {change}
        </Form>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame {...look} title="Enter your code" note="From your authenticator app">
      <CodeForm length={6} label="Code" submitLabel="Verify" busy={busy !== null} error={error} onSubmit={verify}>
        {change}
      </CodeForm>
    </AuthFrame>
  );
}
