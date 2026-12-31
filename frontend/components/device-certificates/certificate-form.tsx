"use client";

import { useState } from "react";

import { Form, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import { displayName } from "@/components/users/users";
import type { User } from "@/lib/types";

export interface CertificateRequest {
  name: string;
  user_id: number | null;
  expires_in_days: number;
}

const lifetimes = [
  { value: "30", label: "1 month" },
  { value: "365", label: "1 year" },
  { value: "1095", label: "3 years" },
  { value: "3650", label: "10 years" }
];

export function CertificateForm({ id, users, onSubmit }: { id: string; users: User[]; onSubmit: (payload: CertificateRequest) => void }) {
  const [name, setName] = useState("");
  const [user, setUser] = useState<string | null>(null);
  const [days, setDays] = useState("365");
  const [checked, setChecked] = useState(false);

  const submit = () => {
    if (!name.trim()) {
      setChecked(true);
      return;
    }
    onSubmit({ name: name.trim(), user_id: user ? Number(user) : null, expires_in_days: Number(days) });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField
        label="Name"
        placeholder="Lena's phone"
        maxLength={64}
        value={name}
        onChange={setName}
        error={checked && !name.trim() && "Enter a name"}
      />
      <Select
        label="Person"
        hint="Needed for services that only let some groups in"
        clearLabel="Nobody"
        placeholder="Nobody"
        options={users.map((item) => ({ value: String(item.id), label: displayName(item) }))}
        value={user}
        onChange={setUser}
      />
      <Select label="Valid for" options={lifetimes} value={days} onChange={(value) => setDays(value ?? "365")} />
    </Form>
  );
}
