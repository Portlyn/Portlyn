"use client";

import { type MouseEvent, useState } from "react";

import styles from "@/components/auth/auth.module.css";
import { Button } from "@/components/ui/button";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";

export function emailProblem(email: string) {
  if (!email.trim()) {
    return "Enter your email";
  }
  return /^\S+@\S+$/.test(email.trim()) ? null : "Enter a valid email address";
}

export function PasswordForm({
  email,
  onEmail,
  submitLabel,
  codeLabel,
  busy,
  error,
  onPassword,
  onPasskey,
  onCode
}: {
  email: string;
  onEmail: (email: string) => void;
  submitLabel: string;
  codeLabel: string;
  busy: string | null;
  error: string | null;
  onPassword: (password: string) => void;
  /** Left out on an address that passkeys do not belong to. */
  onPasskey?: () => void;
  /** Left out when codes by email are turned off. */
  onCode?: () => void;
}) {
  const [password, setPassword] = useState("");
  const [checked, setChecked] = useState<"none" | "email" | "all">("none");
  const problem = emailProblem(email);

  const withEmail = (action: () => void) => (event: MouseEvent<HTMLButtonElement>) => {
    if (problem) {
      setChecked("email");
      event.currentTarget.form?.querySelector<HTMLInputElement>("input[name=email]")?.focus();
      return;
    }
    action();
  };

  return (
    <Form onSubmit={() => (problem || !password ? setChecked("all") : onPassword(password))}>
      <TextField
        label="Email"
        type="email"
        name="email"
        autoComplete="username"
        value={email}
        onChange={onEmail}
        error={checked !== "none" && problem}
        large
      />
      <div className={styles.corner}>
        <PasswordField
          label="Password"
          name="password"
          autoComplete="current-password"
          value={password}
          onChange={setPassword}
          error={checked === "all" && !password && "Enter your password"}
          large
        />
        {onCode ? (
          <Button variant="link" onClick={withEmail(onCode)} disabled={busy !== null}>
            {codeLabel}
          </Button>
        ) : null}
      </div>
      {error ? <Notice>{error}</Notice> : null}
      <Button type="submit" variant="primary" wide busy={busy === "password"}>
        {submitLabel}
      </Button>
      {onPasskey ? (
        <Button wide busy={busy === "passkey"} onClick={withEmail(onPasskey)}>
          Use a passkey
        </Button>
      ) : null}
    </Form>
  );
}
