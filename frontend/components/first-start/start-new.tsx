"use client";

import { useRef, useState } from "react";

import { landingPath } from "@/components/auth/next-path";
import { emailProblem } from "@/components/auth/password-form";
import { useSubmit } from "@/components/auth/use-submit";
import { startNew, waitForHub } from "@/components/first-start/api";
import { newPasswordProblem } from "@/components/first-start/new-password";
import { Button } from "@/components/ui/button";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { getAuthConfig, login } from "@/lib/auth";
import { useT } from "@/lib/language";

export function StartNew({ code, fixedAddress }: { code: string; fixedAddress: string }) {
  const t = useT();
  const { busy, error, run } = useSubmit();
  const [address, setAddress] = useState(() => window.location.host);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [checked, setChecked] = useState(false);
  /** The account exists, a second try only waits and signs in. */
  const created = useRef(false);
  const errors = {
    address: fixedAddress || address.trim() ? null : t("start.enterAddress"),
    email: emailProblem(email),
    password: newPasswordProblem(password)
  };

  const start = async () => {
    if (!created.current) {
      await startNew(code, { address: address.trim(), email: email.trim(), password });
      created.current = true;
    }
    await waitForHub(getAuthConfig);
    const { user } = await login(email.trim(), password);
    window.location.replace(landingPath(null, user.role));
  };

  return (
    <Form
      onSubmit={() => {
        setChecked(true);
        if (Object.values(errors).some(Boolean)) return;
        void run("start", start, t("start.failed"));
      }}
    >
      {fixedAddress ? null : (
        <TextField
          label={t("start.address")}
          hint={t("start.addressHint")}
          name="address"
          inputMode="url"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          value={address}
          onChange={setAddress}
          error={checked && errors.address}
          large
        />
      )}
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
        label={t("password.title")}
        name="new-password"
        autoComplete="new-password"
        hint={t("password.length")}
        value={password}
        onChange={setPassword}
        error={checked && errors.password}
        large
      />
      {error ? <Notice>{error}</Notice> : null}
      <Button type="submit" variant="primary" wide busy={busy !== null}>
        {t("account.create")}
      </Button>
    </Form>
  );
}
