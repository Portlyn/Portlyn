"use client";

import { useState } from "react";

import { EmailCode } from "@/components/auth/email-code";
import { AuthFrame } from "@/components/auth/frame";
import { askForCode } from "@/components/auth/messages";
import { emailProblem } from "@/components/auth/password-form";
import type { RouteViewProps } from "@/components/auth/route-pin";
import { requireReturnTarget } from "@/components/auth/route-target";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Form, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { requestRouteEmailCode, verifyRouteEmailCode } from "@/lib/auth";
import { ownText } from "@/lib/auth-ui";
import { useT } from "@/lib/language";

export function RouteEmail({ look, service, returnTo, title, note, message }: RouteViewProps) {
  const t = useT();
  const { busy, error, run } = useSubmit();
  const [email, setEmail] = useState("");
  const [checked, setChecked] = useState(false);
  const [sent, setSent] = useState<{ code?: string } | null>(null);
  const address = email.trim();
  const problem = emailProblem(email);
  const request = () => askForCode(() => requestRouteEmailCode(service.id, address));

  if (sent) {
    return (
      <EmailCode
        look={look}
        email={address}
        sentCode={sent.code}
        submitLabel={ownText(look.ui, "route_email_verify_label", t("service.open"))}
        request={request}
        verify={async (code) => {
          const target = requireReturnTarget(service, returnTo).toString();
          const response = await verifyRouteEmailCode(service.id, address, code, target);
          window.location.assign(response.bridge_url || target);
        }}
        onBack={() => setSent(null)}
      />
    );
  }

  const submit = () => {
    if (problem) {
      setChecked(true);
      return;
    }
    void run("request", async () => setSent({ code: await request() }), t("code.requestFailed"));
  };

  return (
    <AuthFrame {...look} title={title} note={note}>
      {message}
      <Form onSubmit={submit}>
        <TextField
          label={t("signIn.email")}
          type="email"
          name="email"
          autoComplete="email"
          hint={service.access_method_config?.hint}
          value={email}
          onChange={setEmail}
          error={checked && problem}
          large
          autoFocus
        />
        {error ? <Notice>{error}</Notice> : null}
        <Button type="submit" variant="primary" wide busy={busy !== null}>
          {ownText(look.ui, "route_email_send_label", t("code.send"))}
        </Button>
      </Form>
    </AuthFrame>
  );
}
