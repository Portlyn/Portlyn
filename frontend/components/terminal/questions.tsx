"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { CopyLine } from "@/components/ui/notice";
import { useT } from "@/lib/language";
import type { Prompt } from "./ssh-session";
import styles from "./terminal.module.css";

export function TrustDialog({ name, fingerprint, onAnswer }: { name: string; fingerprint: string; onAnswer: (yes: boolean) => void }) {
  const t = useT();
  return (
    <Dialog
      open
      sticky
      onClose={() => onAnswer(false)}
      title={t("terminal.trustTitle", { name })}
      footer={
        <>
          <Button onClick={() => onAnswer(false)}>{t("action.cancel")}</Button>
          <Button variant="primary" onClick={() => onAnswer(true)}>
            {t("terminal.trust")}
          </Button>
        </>
      }
    >
      <div className={styles.compare}>
        <p>{t("terminal.trustText")}</p>
        <CopyLine value={fingerprint} label={t("terminal.copyFingerprint")} />
      </div>
    </Dialog>
  );
}

const FORM = "terminal-prompt";

export function PromptDialog({ prompt, onAnswer, onCancel }: { prompt: Prompt; onAnswer: (answers: string[]) => void; onCancel: () => void }) {
  const t = useT();
  const [answers, setAnswers] = useState(() => prompt.questions.map(() => ""));
  return (
    <Dialog
      open
      sticky
      onClose={onCancel}
      title={t("signIn.button")}
      footer={
        <>
          <Button onClick={onCancel}>{t("action.cancel")}</Button>
          <Button variant="primary" type="submit" form={FORM}>
            {t("action.continue")}
          </Button>
        </>
      }
    >
      <Form id={FORM} onSubmit={() => onAnswer(answers)}>
        {prompt.text ? <p>{prompt.text}</p> : null}
        {prompt.questions.map((question, index) => {
          const Input = question.echo ? TextField : PasswordField;
          return (
            <Input
              key={index}
              label={question.text}
              value={answers[index]}
              onChange={(value) => setAnswers(answers.map((old, at) => (at === index ? value : old)))}
              autoFocus={index === 0}
              autoComplete="off"
            />
          );
        })}
      </Form>
    </Dialog>
  );
}
