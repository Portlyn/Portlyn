"use client";

import { type ComponentProps, useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { emailProblem } from "@/components/auth/password-form";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { completeAccountSetup } from "@/lib/auth";
import type { User } from "@/lib/types";

export type StepFrame = Pick<ComponentProps<typeof AuthFrame>, "ui" | "progress">;

export function AccountStep({ frame, user, onSaved }: { frame: StepFrame; user: User; onSaved: (user: User) => Promise<void> }) {
  const { busy, error, run } = useSubmit();
  const [email, setEmail] = useState(user.email || "");
  const [password, setPassword] = useState("");
  const [repeated, setRepeated] = useState("");
  const [checked, setChecked] = useState(false);
  const errors = {
    email: emailProblem(email),
    password: password.length < 8 ? "At least 8 characters" : null,
    repeated: password === repeated ? null : "The passwords do not match"
  };

  const submit = () => {
    if (Object.values(errors).some(Boolean)) {
      setChecked(true);
      return;
    }
    void run("save", async () => onSaved(await completeAccountSetup(email.trim(), password)), "The account could not be saved.");
  };

  return (
    <AuthFrame {...frame} title="Set up your account">
      <Form onSubmit={submit}>
        <TextField
          label="Email"
          type="email"
          name="email"
          autoComplete="username"
          value={email}
          onChange={setEmail}
          error={checked && errors.email}
          large
        />
        <PasswordField
          label="New password"
          name="new-password"
          autoComplete="new-password"
          hint="At least 8 characters"
          value={password}
          onChange={setPassword}
          error={checked && errors.password}
          large
        />
        <PasswordField
          label="Repeat password"
          name="repeat-password"
          autoComplete="new-password"
          value={repeated}
          onChange={setRepeated}
          error={checked && errors.repeated}
          large
        />
        {error ? <Notice>{error}</Notice> : null}
        <Button type="submit" variant="primary" wide busy={busy !== null}>
          Continue
        </Button>
      </Form>
    </AuthFrame>
  );
}
