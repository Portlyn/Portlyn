"use client";

import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { authMessage } from "@/components/auth/messages";
import { checkCode, setupState } from "@/components/first-start/api";
import { RestoreBackup } from "@/components/first-start/restore-backup";
import { StartNew } from "@/components/first-start/start-new";
import { Button } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { Form, Segments, TextField } from "@/components/ui/field";
import { mergeAuthUI } from "@/lib/auth-ui";

const ui = mergeAuthUI();

/** The page of a hub without any account. */
export function FirstStart({ initialCode }: { initialCode: string }) {
  const router = useRouter();
  const [code, setCode] = useState(initialCode);
  const [state, setState] = useState<{ step: "checking" } | { step: "code"; error?: string } | { step: "open"; fixedAddress: string }>({
    step: "checking"
  });
  const [way, setWay] = useState<"new" | "restore">("new");

  const check = useCallback(
    async (value: string) => {
      try {
        const { fixed_address } = await checkCode(value);
        setState({ step: "open", fixedAddress: fixed_address });
      } catch (err) {
        const found = setupState(err);
        if (found === "done") {
          router.replace("/login");
          return;
        }
        const wrong = value ? "This code is not valid. A restart makes a new one." : undefined;
        setState({ step: "code", error: found === "wrong-code" ? wrong : authMessage(err, "The hub does not answer.") });
      }
    },
    [router]
  );

  useEffect(() => void check(initialCode), [check, initialCode]);

  if (state.step === "checking") {
    return <LoadingPage />;
  }
  if (state.step === "code") {
    return (
      <AuthFrame ui={ui} title="Set up Portlyn">
        <Form onSubmit={() => void check(code.trim())}>
          <TextField
            label="Setup code"
            hint="Printed in the log of the server"
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            value={code}
            onChange={setCode}
            error={state.error}
            mono
            large
          />
          <Button type="submit" variant="primary" wide>
            Continue
          </Button>
        </Form>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame ui={ui} title="Set up Portlyn">
      <div>
        <Segments
          label="How to begin"
          value={way}
          onChange={setWay}
          options={[
            { value: "new", label: "Start new" },
            { value: "restore", label: "Restore a backup" }
          ]}
        />
      </div>
      {way === "new" ? <StartNew code={code.trim()} fixedAddress={state.fixedAddress} /> : <RestoreBackup code={code.trim()} />}
    </AuthFrame>
  );
}
