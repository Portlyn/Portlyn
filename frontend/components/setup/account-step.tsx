"use client";

import { type ComponentProps, useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { emailProblem } from "@/components/auth/password-form";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { completeAccountSetup } from "@/lib/auth";
import { useT } from "@/lib/language";
import type { User } from "@/lib/types";

export type StepFrame = Pick<ComponentProps<typeof AuthFrame>, "ui" | "progress">;

export function AccountStep({ frame, user, onSaved }: { frame: StepFrame; user: User; onSaved: (user: User) => Promise<void> }) {
  const t = useT();
  const { busy, error, run } = useSubmit();
  const [email, setEmail] = useState(user.email || "");
  const [password, setPassword] = useState("");
  const [repeated, setRepeated] = useState("");
  const [checked, setChecked] = useState(false);
  const errors = {
    email: emailProblem(email),
    password: password.length < 8 ? t("password.length") : null,
    repeated: password === repeated ? null : t("password.mismatch")
  };

  const submit = () => {
    if (Object.values(errors).some(Boolean)) {
      setChecked(true);
      return;
    }
    void run("save", async () => onSaved(await completeAccountSetup(email.trim(), password)), t("setup.accountFailed"));
  };

  return (
    <AuthFrame {...frame} title={t("setup.accountTitle")}>
      <Form onSubmit={submit}>
        <TextField
          label={t("signIn.email")}
          type="email"
          name="email"
          autoComplete="username"
          value={email}
          onChange={setEmail}
          error={checked && errors.email}
          large
        />
        <PasswordField
          label={t("password.new")}
          name="new-password"
          autoComplete="new-password"
          hint={t("password.length")}
          value={password}
          onChange={setPassword}
          error={checked && errors.password}
          large
        />
        <PasswordField
          label={t("password.repeat")}
          name="repeat-password"
          autoComplete="new-password"
          value={repeated}
          onChange={setRepeated}
          error={checked && errors.repeated}
          large
        />
        {error ? <Notice>{error}</Notice> : null}
        <Button type="submit" variant="primary" wide busy={busy !== null}>
          {t("action.continue")}
        </Button>
      </Form>
    </AuthFrame>
  );
}
