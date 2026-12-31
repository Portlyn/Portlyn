"use client";

import { Field } from "@base-ui/react/field";
import { type ReactNode, useState } from "react";

import styles from "@/components/auth/auth.module.css";
import { Button } from "@/components/ui/button";
import { CodeInput, Form } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { useT } from "@/lib/language";

/** Boxes for a code of a fixed length. Sends it as soon as it is complete. */
export function CodeForm({
  length,
  letters,
  label,
  submitLabel,
  busy,
  error,
  autoFocus = true,
  onSubmit,
  children
}: {
  length: number;
  letters?: boolean;
  label: string;
  submitLabel: string;
  busy: boolean;
  error: string | null;
  autoFocus?: boolean;
  onSubmit: (code: string) => Promise<boolean>;
  children?: ReactNode;
}) {
  const t = useT();
  const [code, setCode] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [incomplete, setIncomplete] = useState(false);

  const submit = async (value: string) => {
    if (value.length < length) {
      setIncomplete(true);
      return;
    }
    if (!busy && !(await onSubmit(value))) {
      setCode("");
      setAttempt((current) => current + 1);
    }
  };

  return (
    <Form onSubmit={() => void submit(code)}>
      <Field.Root>
        <Field.Label className={styles.hidden}>{label}</Field.Label>
        <CodeInput
          key={attempt}
          length={length}
          letters={letters}
          label={label}
          value={code}
          onChange={(value) => {
            setCode(value);
            setIncomplete(false);
          }}
          onComplete={(value) => void submit(value)}
          autoFocus={autoFocus || attempt > 0}
        />
      </Field.Root>
      {incomplete ? <Notice>{t("code.incomplete", { length })}</Notice> : error ? <Notice>{error}</Notice> : null}
      <Button type="submit" variant="primary" wide busy={busy}>
        {submitLabel}
      </Button>
      {children}
    </Form>
  );
}
