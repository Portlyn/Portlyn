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
  const [method, setMethod] = useState<Method>(() => (passkeys && passkeysSupported() ? "passkey" : "app"));
  const [codes, setCodes] = useState<string[] | null>(null);
  const [saved, setSaved] = useState(false);
  const { busy, error, run } = useSubmit();

  if (codes) {
    return (
      <AuthFrame {...frame} title="Save your recovery codes" note="Each one works once if you lose your authenticator. They are shown only now.">
        <RecoveryCodes codes={codes} />
        <Checkbox label="I saved these codes" checked={saved} onChange={setSaved} />
        <Button variant="primary" wide disabled={!saved} onClick={onAdded}>
          Continue
        </Button>
      </AuthFrame>
    );
  }

  return (
    <AuthFrame {...frame} title="Add a second factor" note={maySkipFactor(user) ? undefined : "Required for admins on this server"}>
      {passkeys ? (
        <div>
          <Segments
            label="Second factor"
            value={method}
            onChange={setMethod}
            options={[
              { value: "passkey", label: "Passkey" },
              { value: "app", label: "Authenticator app" }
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
                "This step could not be skipped."
              )
            }
          >
            Skip for now
          </Button>
        </>
      ) : null}
    </AuthFrame>
  );
}

function PasskeyForm({ onAdded }: { onAdded: () => void }) {
  const { busy, error, run } = useSubmit();
  const [name, setName] = useState("");
  const add = async () => {
    if (await run("add", () => registerPasskey(name), "The passkey could not be added.")) {
      onAdded();
    }
  };
  return (
    <Form onSubmit={() => void add()}>
      <TextField label="Name" placeholder="MacBook" value={name} onChange={setName} large />
      {error ? <Notice>{error}</Notice> : null}
      <Button type="submit" variant="primary" wide busy={busy !== null}>
        Add passkey
      </Button>
    </Form>
  );
}
