"use client";

import { useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Form, PasswordField, Segments, TextArea, TextField } from "@/components/ui/field";
import type { Credentials } from "./ssh-session";

export function SshForm({ username, busy, onSubmit }: { username: string; busy: boolean; onSubmit: (credentials: Credentials) => void }) {
  const [name, setName] = useState(username);
  const [way, setWay] = useState<"password" | "key">("password");
  const [password, setPassword] = useState("");
  const [privateKey, setPrivateKey] = useState("");
  const [checked, setChecked] = useState(false);
  const file = useRef<HTMLInputElement>(null);

  const submit = () => {
    if (!name.trim() || (way === "key" && !privateKey.trim())) {
      setChecked(true);
      return;
    }
    onSubmit({
      username: name.trim(),
      password: way === "password" ? password : "",
      privateKey: way === "key" ? `${privateKey.trim()}\n` : ""
    });
  };

  return (
    <Form onSubmit={submit}>
      <TextField
        label="User name"
        value={name}
        onChange={setName}
        error={checked && !name.trim() && "Enter a user name"}
        autoComplete="username"
        autoCapitalize="none"
        spellCheck={false}
        autoFocus={!username}
      />
      <Segments
        label="Sign in with"
        value={way}
        onChange={setWay}
        options={[
          { value: "password", label: "Password" },
          { value: "key", label: "Private key" }
        ]}
      />
      {way === "password" ? (
        <PasswordField label="Password" value={password} onChange={setPassword} autoComplete="current-password" autoFocus={Boolean(username)} />
      ) : (
        <>
          <TextArea
            label="Private key"
            value={privateKey}
            onChange={setPrivateKey}
            error={checked && !privateKey.trim() && "Paste a key or choose a file"}
            placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
            rows={5}
            mono
            autoComplete="off"
            spellCheck={false}
          />
          <input
            ref={file}
            type="file"
            hidden
            onChange={(event) => {
              const chosen = event.currentTarget.files?.[0];
              event.currentTarget.value = "";
              if (chosen && chosen.size < 64 * 1024) void chosen.text().then(setPrivateKey);
            }}
          />
          <Button onClick={() => file.current?.click()}>Choose file</Button>
        </>
      )}
      <Button variant="primary" type="submit" wide busy={busy}>
        Connect
      </Button>
    </Form>
  );
}
