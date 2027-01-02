"use client";

import { useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { passkeysSupported, registerPasskey } from "@/components/auth/passkeys";
import { useSubmit } from "@/components/auth/use-submit";
import { AuthenticatorSetup } from "@/components/security/authenticator-setup";
import { RecoveryCodes } from "@/components/security/recovery-codes";
import type { StepFrame } from "@/components/setup/account-step";
import { maySkipFactor } from "@/components/setup/steps";
import { Button } from "@/components/ui/button";
import { Checkbox, Form, Segments, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { dismissBootstrap } from "@/lib/auth";
import { useT } from "@/lib/language";
import type { User } from "@/lib/types";

type Method = "passkey" | "app";

export function FactorStep({
  frame,
  user,
  passkeys,
  onAdded,
  onSkipped
}: {
  frame: StepFrame;
  user: User;
  /** False on an address that is not the final one, a passkey belongs to a host. */
  passkeys: boolean;
  onAdded: () => void;
  onSkipped: () => Promise<void>;
}) {
  const t = useT();
  const [method, setMethod] = useState<Method>(() => (passkeys && passkeysSupported() ? "passkey" : "app"));
  const [codes, setCodes] = useState<string[] | null>(null);
  const [saved, setSaved] = useState(false);
  const { busy, error, run } = useSubmit();

  if (codes) {
    return (
      <AuthFrame {...frame} title={t("setup.codesTitle")} note={t("setup.codesNote")}>
        <RecoveryCodes codes={codes} />
        <Checkbox label={t("setup.codesSaved")} checked={saved} onChange={setSaved} />
        <Button variant="primary" wide disabled={!saved} onClick={onAdded}>
          {t("action.continue")}
        </Button>
      </AuthFrame>
    );
  }

  return (
    <AuthFrame {...frame} title={t("setup.factorTitle")} note={maySkipFactor(user) ? undefined : t("setup.factorRequired")}>
      {passkeys ? (
        <div>
          <Segments
            label={t("setup.factor")}
            value={method}
            onChange={setMethod}
            options={[
              { value: "passkey", label: t("setup.passkey") },
              { value: "app", label: t("app.title") }
            ]}
          />
        </div>
      ) : null}
      {method === "passkey" ? <PasskeyForm onAdded={onAdded} /> : <AuthenticatorSetup onEnabled={setCodes} />}
      {maySkipFactor(user) ? (
        <>
          {error ? <Notice>{error}</Notice> : null}
          <Button
            variant="quiet"
            wide
            busy={busy !== null}
            onClick={() =>
              void run(
                "skip",
                async () => {
                  await dismissBootstrap();
                  await onSkipped();
                },
                t("setup.skipFailed")
              )
            }
          >
            {t("setup.skip")}
          </Button>
        </>
      ) : null}
    </AuthFrame>
  );
}

function PasskeyForm({ onAdded }: { onAdded: () => void }) {
  const t = useT();
  const { busy, error, run } = useSubmit();
  const [name, setName] = useState("");
  const add = async () => {
    if (await run("add", () => registerPasskey(name), t("passkey.addFailed"))) {
      onAdded();
    }
  };
  return (
    <Form onSubmit={() => void add()}>
      <TextField label={t("field.name")} placeholder="MacBook" value={name} onChange={setName} large />
      {error ? <Notice>{error}</Notice> : null}
      <Button type="submit" variant="primary" wide busy={busy !== null}>
        {t("passkey.add")}
      </Button>
    </Form>
  );
}
