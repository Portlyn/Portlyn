"use client";

import { useState } from "react";

import { subnetsOf } from "@/components/nodes/nodes";
import { Form, TextArea, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { MultiSelect } from "@/components/ui/select";
import type { Node } from "@/lib/types";

export interface DevicePayload {
  name: string;
  description: string;
  allowed_node_ids: number[];
}

export function DeviceForm({ id, nodes, onSubmit }: { id: string; nodes: Node[]; onSubmit: (payload: DevicePayload) => void }) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [nodeIDs, setNodeIDs] = useState<string[]>([]);
  const [checked, setChecked] = useState(false);
  const options = nodes
    .filter((node) => subnetsOf(node).length > 0)
    .map((node) => ({ value: String(node.id), label: `${node.name}, ${subnetsOf(node).join(", ")}` }));
  const errors = {
    name: name.trim() ? null : "A name is needed",
    nodes: nodeIDs.length > 0 ? null : "At least one node"
  };

  const submit = () => {
    if (errors.name || errors.nodes) {
      setChecked(true);
      return;
    }
    onSubmit({ name: name.trim(), description: description.trim(), allowed_node_ids: nodeIDs.map(Number) });
  };

  return (
    <Form id={id} onSubmit={submit}>
      {options.length === 0 ? (
        <Notice tone="warn">No node shares a network yet. Add subnets to a node first, otherwise a device cannot reach anything.</Notice>
      ) : null}
      <TextField label="Name" placeholder="Phone" value={name} onChange={setName} error={checked && errors.name} />
      <MultiSelect
        label="Can reach"
        hint="Only nodes with subnets can be chosen"
        placeholder="Select nodes"
        options={options}
        values={nodeIDs}
        onChange={setNodeIDs}
        error={checked && errors.nodes}
      />
      <TextArea label="Description" rows={3} value={description} onChange={setDescription} />
    </Form>
  );
}
