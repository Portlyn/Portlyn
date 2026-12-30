"use client";

import { useState } from "react";

import { Choices, Form, TextField } from "@/components/ui/field";
import type { ApiToken } from "@/lib/types";

export interface TokenRequest {
  name: string;
  role: ApiToken["role"];
  expires_in_days?: number;
}

export function TokenForm({ id, onSubmit }: { id: string; onSubmit: (payload: TokenRequest) => void }) {
  const [name, setName] = useState("");
  const [role, setRole] = useState<ApiToken["role"]>("viewer");
  const [days, setDays] = useState("");
  const [checked, setChecked] = useState(false);

  const count = Number(days);
  const errors = {
    name: name.trim() ? null : "Enter a name",
    days: days === "" || (Number.isInteger(count) && count >= 1 && count <= 3650) ? null : "Between 1 and 3650 days"
  };

  const submit = () => {
    if (errors.name || errors.days) {
      setChecked(true);
      return;
    }
    onSubmit({ name: name.trim(), role, ...(days === "" ? {} : { expires_in_days: count }) });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField label="Name" placeholder="Backup script" maxLength={200} value={name} onChange={setName} error={checked && errors.name} />
      <Choices
        label="Access"
        value={role}
        onChange={setRole}
        options={[
          { value: "viewer", label: "Read only" },
          { value: "admin", label: "Full access", hint: "Can change and delete everything" }
        ]}
      />
      <TextField
        label="Valid for days"
        placeholder="No limit"
        type="number"
        min={1}
        max={3650}
        value={days}
        onChange={setDays}
        error={checked && errors.days}
      />
    </Form>
  );
}
