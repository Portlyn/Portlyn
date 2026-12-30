"use client";

import { useState } from "react";

import { Form, TextArea, TextField } from "@/components/ui/field";
import type { Group } from "@/lib/types";

export type GroupPayload = Pick<Group, "name" | "description">;

export function GroupForm({ id, group, onSubmit }: { id: string; group: Group | null; onSubmit: (payload: GroupPayload) => void }) {
  const [name, setName] = useState(group?.name ?? "");
  const [description, setDescription] = useState(group?.description ?? "");
  const [checked, setChecked] = useState(false);
  const error = name.trim().length < 2 ? "At least 2 characters" : null;

  return (
    <Form id={id} onSubmit={() => (error ? setChecked(true) : onSubmit({ name: name.trim(), description: description.trim() }))}>
      <TextField label="Name" placeholder="Family" value={name} onChange={setName} error={checked && error} />
      <TextArea label="Description" rows={3} value={description} onChange={setDescription} />
    </Form>
  );
}
