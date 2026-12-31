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
import { languageReady, useT } from "@/lib/language";

const ui = mergeAuthUI();

/** The page of a hub without any account. */
export function FirstStart({ initialCode }: { initialCode: string }) {
  const t = useT();
  const router = useRouter();
  const [code, setCode] = useState(initialCode);
  const [state, setState] = useState<{ step: "checking" } | { step: "code"; error?: unknown } | { step: "open"; fixedAddress: string }>({
    step: "checking"
  });
  const [way, setWay] = useState<"new" | "restore">("new");

  const check = useCallback(
    async (value: string) => {
      try {
        const { fixed_address } = await checkCode(value);
        await languageReady();
        setState({ step: "open", fixedAddress: fixed_address });
      } catch (err) {
        const found = setupState(err);
        if (found === "done") {
          router.replace("/login");
          return;
        }
        await languageReady();
        setState({ step: "code", error: found === "wrong-code" && !value ? undefined : err });
      }
    },
    [router]
  );

  useEffect(() => void check(initialCode), [check, initialCode]);

  if (state.step === "checking") {
    return <LoadingPage />;
  }
  if (state.step === "code") {
    const wrong = setupState(state.error) === "wrong-code";
    const problem = state.error ? (wrong ? t("start.codeWrong") : authMessage(state.error, t("start.noAnswer"))) : undefined;
    return (
      <AuthFrame ui={ui} title={t("start.title")}>
        <Form onSubmit={() => void check(code.trim())}>
          <TextField
            label={t("start.code")}
            hint={t("start.codeHint")}
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            value={code}
            onChange={setCode}
            error={problem}
            mono
            large
          />
          <Button type="submit" variant="primary" wide>
            {t("action.continue")}
          </Button>
        </Form>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame ui={ui} title={t("start.title")}>
      <div>
        <Segments
          label={t("start.way")}
          value={way}
          onChange={setWay}
          options={[
            { value: "new", label: t("start.new") },
            { value: "restore", label: t("start.restoreBackup") }
          ]}
        />
      </div>
      {way === "new" ? <StartNew code={code.trim()} fixedAddress={state.fixedAddress} /> : <RestoreBackup code={code.trim()} />}
    </AuthFrame>
  );
}
