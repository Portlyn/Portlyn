"use client";

import { useState } from "react";

import { Form, PasswordField, Segments, Switch, TextField } from "@/components/ui/field";
import type { User, UserPayload, UserRole } from "@/lib/types";

const MIN_PASSWORD = 8;

/** `own` hides what would lock the signed-in user out of the dashboard. */
export function UserForm({
  id,
  user,
  own,
  onSubmit
}: {
  id: string;
  user: User | null;
  own: boolean;
  onSubmit: (payload: Partial<UserPayload>) => void;
}) {
  const [email, setEmail] = useState(user?.email ?? "");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<UserRole>(user?.role ?? "viewer");
  const [active, setActive] = useState(user?.active ?? true);
  const [checked, setChecked] = useState(false);
  const passwordNeeded = user === null || password !== "";
  const errors = {
    email: /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim()) ? null : "An email address",
    password: passwordNeeded && password.length < MIN_PASSWORD ? `At least ${MIN_PASSWORD} characters` : null
  };

  const submit = () => {
    if (errors.email || errors.password) {
      setChecked(true);
      return;
    }
    onSubmit({
      email: email.trim(),
      ...(own ? {} : { role, active }),
      ...(password ? { password } : {})
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField
        label="Email"
        type="email"
        autoComplete="off"
        value={email}
        onChange={setEmail}
        error={checked && errors.email}
      />
      <PasswordField
        label={user ? "New password" : "Password"}
        placeholder={user ? "Unchanged" : undefined}
        hint={user && !password ? undefined : "Has to be changed at the next login"}
        autoComplete="new-password"
        value={password}
        onChange={setPassword}
        error={checked && errors.password}
      />
      {own ? null : (
        <>
          <div>
            <Segments
              label="Role"
              value={role}
              onChange={setRole}
              options={[
                { value: "viewer", label: "Viewer" },
                { value: "admin", label: "Admin" }
              ]}
            />
          </div>
          <Switch label="Can sign in" checked={active} onChange={setActive} />
        </>
      )}
    </Form>
  );
}
