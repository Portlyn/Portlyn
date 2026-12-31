"use client";

import { useState } from "react";

import { accessOf, accessOptions, portsProblem } from "@/components/devices/device-access";
import { Form, TextArea, TextField } from "@/components/ui/field";
import { MultiSelect, Select } from "@/components/ui/select";
import type { MeshClient, Node, User } from "@/lib/types";

export interface DeviceDraft {
  name: string;
  description: string;
  user_id: number;
  ports: string;
  /** Values of `accessOptions`. */
  selected: string[];
}

export function DeviceForm({
  id,
  device,
  nodes,
  users,
  children,
  onSubmit
}: {
  id: string;
  device?: MeshClient;
  nodes: Node[];
  users: User[];
  children?: React.ReactNode;
  onSubmit: (draft: DeviceDraft) => void;
}) {
  const options = accessOptions(nodes);
  const [name, setName] = useState(device?.name ?? "");
  const [description, setDescription] = useState(device?.description ?? "");
  const [userID, setUserID] = useState(device?.user_id ? String(device.user_id) : null);
  const [selected, setSelected] = useState(() => (device ? accessOf(device, nodes) : []));
  const [ports, setPorts] = useState(device?.ports ?? "");
  const [checked, setChecked] = useState(false);
  const errors = { name: name.trim() ? null : "A name is needed", ports: portsProblem(ports) };

  const submit = () => {
    if (errors.name || errors.ports) {
      setChecked(true);
      return;
    }
    onSubmit({ name: name.trim(), description: description.trim(), user_id: Number(userID ?? 0), ports: ports.trim(), selected });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField label="Name" placeholder="Phone" value={name} onChange={setName} error={checked && errors.name} />
      <Select
        label="Belongs to"
        hint="Opens services as this person, without signing in"
        value={userID}
        onChange={setUserID}
        clearLabel="Nobody"
        placeholder="Nobody"
        options={users.map((user) => ({ value: String(user.id), label: user.email }))}
      />
      {options.length > 0 ? (
        <MultiSelect label="Can reach" placeholder="Services only" options={options} values={selected} onChange={setSelected} />
      ) : null}
      {selected.length > 0 ? (
        <TextField
          label="Only these ports"
          hint="For example 443, 8000-8100"
          placeholder="All"
          value={ports}
          onChange={setPorts}
          error={checked && errors.ports}
        />
      ) : null}
      {children}
      <TextArea label="Description" rows={3} value={description} onChange={setDescription} />
    </Form>
  );
}
