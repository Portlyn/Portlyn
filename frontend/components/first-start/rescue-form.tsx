"use client";

import { useEffect, useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { landingPath } from "@/components/auth/next-path";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { useSubmit } from "@/components/auth/use-submit";
import { rescue } from "@/components/first-start/api";
import { newPasswordProblem } from "@/components/first-start/new-password";
import { Button } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { Form, PasswordField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { useT } from "@/lib/language";

/** Opened with the link from "portlyn rescue". */
export function RescueForm() {
  const t = useT();
  const config = useAuthConfig();
  const { busy, error, run } = useSubmit();
  const [token, setToken] = useState<string | null>(null);
  const [password, setPassword] = useState("");
  const [checked, setChecked] = useState(false);
  const problem = newPasswordProblem(password);

  useEffect(() => setToken(window.location.hash.slice(1)), []);

  if (!config || token === null) {
    return <LoadingPage />;
  }
  if (!token) {
    return (
      <AuthFrame ui={config.ui} title={t("rescue.incomplete")}>
        <Notice>{t("rescue.copyAll")}</Notice>
      </AuthFrame>
    );
  }
  const save = async () => {
    const { user } = await rescue(token, password);
    window.location.replace(landingPath(null, user.role));
  };
  return (
    <AuthFrame ui={config.ui} title={t("rescue.title")}>
      <Form
        onSubmit={() => {
          setChecked(true);
          if (!problem) void run("save", save, t("rescue.saveFailed"));
        }}
      >
        <PasswordField
          label={t("password.new")}
          name="new-password"
          autoComplete="new-password"
          hint={t("password.length")}
          value={password}
          onChange={setPassword}
          error={checked && problem}
          large
        />
        {error ? <Notice>{error}</Notice> : null}
        <Button type="submit" variant="primary" wide busy={busy !== null}>
          {t("rescue.save")}
        </Button>
      </Form>
    </AuthFrame>
  );
}
