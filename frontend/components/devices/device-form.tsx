"use client";

import { useState } from "react";

import { networksOf, nodesOf, portsProblem } from "@/components/devices/devices";
import { subnetsOf } from "@/components/nodes/nodes";
import { Form, TextArea, TextField } from "@/components/ui/field";
import { MultiSelect, Select } from "@/components/ui/select";
import type { MeshClient, Node, User } from "@/lib/types";

export interface DevicePayload {
  name: string;
  description: string;
  user_id: number;
  allowed_node_ids: number[];
  networks: string[];
  ports: string;
}

export function DeviceForm({
  id,
  device,
  nodes,
  users,
  onSubmit
}: {
  id: string;
  device?: MeshClient;
  nodes: Node[];
  users: User[];
  onSubmit: (payload: DevicePayload) => void;
}) {
  const [name, setName] = useState(device?.name ?? "");
  const [description, setDescription] = useState(device?.description ?? "");
  const [userID, setUserID] = useState(device?.user_id ? String(device.user_id) : null);
  const [nodeIDs, setNodeIDs] = useState(device ? nodesOf(device, nodes).map((node) => String(node.id)) : []);
  const [networks, setNetworks] = useState(device?.networks ? networksOf(device, nodes) : []);
  const [ports, setPorts] = useState(device?.ports ?? "");
  const [checked, setChecked] = useState(false);

  const options = nodes
    .filter((node) => subnetsOf(node).length > 0 || nodeIDs.includes(String(node.id)))
    .map((node) => ({ value: String(node.id), label: [node.name, ...subnetsOf(node)].join(", ") }));
  const offered = [...new Set(nodes.filter((node) => nodeIDs.includes(String(node.id))).flatMap(subnetsOf))];
  const errors = { name: name.trim() ? null : "A name is needed", ports: portsProblem(ports) };

  const submit = () => {
    if (errors.name || errors.ports) {
      setChecked(true);
      return;
    }
    onSubmit({
      name: name.trim(),
      description: description.trim(),
      user_id: Number(userID ?? 0),
      allowed_node_ids: nodeIDs.map(Number),
      networks: networks.filter((network) => offered.includes(network)),
      ports: ports.trim()
    });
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
        <MultiSelect label="Networks behind" placeholder="None" options={options} values={nodeIDs} onChange={setNodeIDs} />
      ) : null}
      {offered.length > 1 ? (
        <MultiSelect
          label="Only these networks"
          placeholder="All"
          options={offered.map((network) => ({ value: network, label: network }))}
          values={networks}
          onChange={setNetworks}
        />
      ) : null}
      {nodeIDs.length > 0 ? (
        <TextField
          label="Only these ports"
          hint="For example 443, 8000-8100"
          placeholder="All"
          value={ports}
          onChange={setPorts}
          error={checked && errors.ports}
        />
      ) : null}
      <TextArea label="Description" rows={3} value={description} onChange={setDescription} />
    </Form>
  );
}
