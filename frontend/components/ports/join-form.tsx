"use client";

import { useState } from "react";

import { Form, Segments, TextField } from "@/components/ui/field";
import { MultiSelect } from "@/components/ui/select";
import { endOf, type JoinEnd, joinEnds, portsOfServer } from "@/lib/join";
import { formatPortRange, protocolLabel } from "@/lib/port-forwards";
import type { PortForward } from "@/lib/types";

export interface JoinPayload {
  name: string;
  port_forward_ids: number[];
  expires_at: string | null;
}

export function JoinForm({
  id,
  port,
  ports,
  onSubmit
}: {
  id: string;
  port: PortForward | null;
  ports: PortForward[];
  onSubmit: (payload: JoinPayload) => void;
}) {
  const [name, setName] = useState(port?.name ?? "");
  const [chosen, setChosen] = useState<string[]>(() => (port ? portsOfServer(port, ports).map(String) : []));
  const [end, setEnd] = useState<JoinEnd>("tonight");
  const [checked, setChecked] = useState(false);

  const opened = ports.filter((item) => chosen.includes(String(item.id)) && !item.join_required);
  const errors = {
    name: name.trim().length < 2 ? "At least 2 characters" : null,
    ports: chosen.length === 0 ? "Choose a port" : null
  };

  return (
    <Form
      id={id}
      onSubmit={() => {
        if (errors.name || errors.ports) {
          setChecked(true);
          return;
        }
        onSubmit({ name: name.trim(), port_forward_ids: chosen.map(Number), expires_at: endOf(end) });
      }}
    >
      <TextField label="Name" hint="Friends see it" value={name} onChange={setName} error={checked && errors.name} />
      <MultiSelect
        label="Ports"
        hint={opened.length > 0 ? "Everybody else is kept out from now on" : undefined}
        placeholder="Choose ports"
        values={chosen}
        onChange={setChosen}
        options={ports.map((item) => ({
          value: String(item.id),
          label: `${item.name}, ${formatPortRange(item.listen_port, item.port_count)} ${protocolLabel(item.protocol)}`
        }))}
        error={checked && errors.ports}
      />
      <Segments label="Open until" value={end} onChange={setEnd} options={joinEnds} />
    </Form>
  );
}
