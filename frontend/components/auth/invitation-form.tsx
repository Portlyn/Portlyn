"use client";

import { useState } from "react";
import { Or } from "@/components/auth/frame";
import { createInvitationPasskey, passkeysSupported } from "@/components/auth/passkeys";
import { emailProblem } from "@/components/auth/password-form";
import { ProviderButtons } from "@/components/auth/provider-buttons";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { acceptWithPassword, type OpenInvitation } from "@/lib/people";
import type { AuthConfigResponse, User } from "@/lib/types";

const MIN_PASSWORD = 8;

/** Turns an invitation into an account, with a password, a passkey or a provider. */
export function InvitationForm({
  config,
  token,
  person,
  onSignedIn
}: {
  config: AuthConfigResponse;
  token: string;
  person: OpenInvitation;
  onSignedIn: (user: User) => void;
}) {
  const [email, setEmail] = useState(person.email);
  const [name, setName] = useState(person.name);
  const [password, setPassword] = useState("");
  const [checked, setChecked] = useState<"none" | "email" | "all">("none");
  const { busy, error, run } = useSubmit();

  const problem = emailProblem(email);
  const tooShort = password.length < MIN_PASSWORD;
  const account = { token, email: email.trim(), display_name: name.trim() };

  const withPassword = () => {
    if (problem || tooShort) {
      setChecked("all");
      return;
    }
    void run("password", async () => onSignedIn(await acceptWithPassword(account, password)), "Your account could not be created. Try again.");
  };
  const withPasskey = () => {
    if (problem) {
      setChecked("email");
      return;
    }
    void run("passkey", async () => onSignedIn(await createInvitationPasskey(account)), "The passkey could not be created. Try again.");
  };

  const providers = (
    <ProviderButtons
      providers={person.providers}
      ui={config.ui}
      label="login_oidc_label"
      next="/"
      primary={config.local_login_disabled}
      busy={busy}
      run={run}
    />
  );
  if (config.local_login_disabled) {
    return (
      <>
        {error ? <Notice>{error}</Notice> : null}
        {providers}
      </>
    );
  }
  return (
    <Form onSubmit={withPassword}>
      {providers}
      {person.providers.length > 0 ? <Or /> : null}
      {person.email ? (
        // Password managers save the address together with the password.
        <input type="email" name="email" autoComplete="username" value={person.email} readOnly hidden />
      ) : (
        <TextField
          label="Email"
          type="email"
          name="email"
          autoComplete="username"
          value={email}
          onChange={setEmail}
          error={checked !== "none" && problem}
          large
        />
      )}
      <TextField label="Your name" name="name" autoComplete="name" placeholder="None" maxLength={255} value={name} onChange={setName} large />
      <PasswordField
        label="Password"
        name="password"
        autoComplete="new-password"
        value={password}
        onChange={setPassword}
        error={checked === "all" && tooShort && `At least ${MIN_PASSWORD} characters`}
        large
      />
      {error ? <Notice>{error}</Notice> : null}
      <Button type="submit" variant="primary" wide busy={busy === "password"} disabled={busy !== null}>
        Create account
      </Button>
      {config.passkeys_here && passkeysSupported() ? (
        <Button wide busy={busy === "passkey"} disabled={busy !== null} onClick={withPasskey}>
          Use a passkey instead
        </Button>
      ) : null}
    </Form>
  );
}
