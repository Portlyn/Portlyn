"use client";

import { useState } from "react";

import { Form, Segments, TextField } from "@/components/ui/field";
import { MultiSelect, Select } from "@/components/ui/select";
import { effectiveSource, whoOf } from "@/lib/service-access";
import type { Group, Service, UserRole } from "@/lib/types";

export interface InvitePayload {
  name: string;
  email: string;
  role: UserRole;
  group_ids: number[];
  service_ids: number[];
  expires_in_days: number;
}

export function InviteForm({
  id,
  groups,
  services,
  onSubmit
}: {
  id: string;
  groups: Group[];
  services: Service[];
  onSubmit: (payload: InvitePayload) => void;
}) {
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [role, setRole] = useState<UserRole>("viewer");
  const [memberOf, setMemberOf] = useState<string[]>([]);
  const [opens, setOpens] = useState<string[]>([]);
  const [days, setDays] = useState("7");
  const [checked, setChecked] = useState(false);

  const limited = services.filter((service) => whoOf(effectiveSource(service)) === "members");
  const problem = email.trim()
    ? /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim())
      ? null
      : { email: "An email address" }
    : name.trim()
      ? null
      : { name: "A name or an email" };

  const submit = () => {
    if (problem) {
      setChecked(true);
      return;
    }
    onSubmit({
      name: name.trim(),
      email: email.trim(),
      role,
      group_ids: memberOf.map(Number),
      service_ids: opens.map(Number),
      expires_in_days: Number(days)
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField label="Name" autoComplete="off" value={name} onChange={setName} error={checked && problem?.name} />
      <TextField label="Email" type="email" autoComplete="off" placeholder="None" value={email} onChange={setEmail} error={checked && problem?.email} />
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
      {groups.length > 0 ? (
        <MultiSelect
          label="Groups"
          placeholder="None"
          options={groups.map((group) => ({ value: String(group.id), label: group.name }))}
          values={memberOf}
          onChange={setMemberOf}
        />
      ) : null}
      {limited.length > 0 ? (
        <MultiSelect
          label="Services"
          placeholder="None"
          options={limited.map((service) => ({ value: String(service.id), label: service.name }))}
          values={opens}
          onChange={setOpens}
        />
      ) : null}
      <Select
        label="Valid for"
        value={days}
        onChange={(next) => setDays(next ?? "7")}
        options={[
          { value: "1", label: "1 day" },
          { value: "7", label: "7 days" },
          { value: "30", label: "30 days" }
        ]}
      />
    </Form>
  );
}
