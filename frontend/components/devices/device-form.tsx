"use client";

import { useState } from "react";

import { accessOf, accessOptions } from "@/components/devices/device-access";
import { LinkButton } from "@/components/ui/button";
import { Form, TextArea, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { MultiSelect } from "@/components/ui/select";
import type { MeshClient, Node } from "@/lib/types";

export interface DeviceDraft {
  name: string;
  description: string;
  /** Values of `accessOptions`. */
  selected: string[];
}

export function DeviceForm({
  id,
  device,
  nodes,
  children,
  onSubmit
}: {
  id: string;
  device?: MeshClient;
  nodes: Node[];
  children?: React.ReactNode;
  onSubmit: (draft: DeviceDraft) => void;
}) {
  const options = accessOptions(nodes);
  const [name, setName] = useState(device?.name ?? "");
  const [description, setDescription] = useState(device?.description ?? "");
  const [selected, setSelected] = useState(() => (device ? accessOf(device, nodes) : options.length === 1 ? [options[0].value] : []));
  const [checked, setChecked] = useState(false);
  const errors = {
    name: name.trim() ? null : "A name is needed",
    selected: selected.length > 0 ? null : "At least one network"
  };

  const submit = () => {
    if (errors.name || errors.selected) {
      setChecked(true);
      return;
    }
    onSubmit({ name: name.trim(), description: description.trim(), selected });
  };

  return (
    <Form id={id} onSubmit={submit}>
      {options.length === 0 ? (
        <Notice tone="warn" action={<LinkButton href="/nodes">Nodes</LinkButton>}>
          No node shares a network yet, so a device cannot reach anything.
        </Notice>
      ) : null}
      <TextField label="Name" placeholder="Phone" value={name} onChange={setName} error={checked && errors.name} />
      <MultiSelect
        label="Can reach"
        placeholder="Select networks"
        options={options}
        values={selected}
        onChange={setSelected}
        error={checked && errors.selected}
      />
      {children}
      <TextArea label="Description" rows={3} value={description} onChange={setDescription} />
    </Form>
  );
}
