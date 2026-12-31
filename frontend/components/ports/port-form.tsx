"use client";

import { useState } from "react";

import { AccessLimits } from "@/components/access/access-limits";
import { type OwnRefusal, ownRefusal } from "@/components/access/own-access";
import { LastRefusal } from "@/components/ports/last-refusal";
import { ConfirmDialog } from "@/components/ui/dialog";
import { FieldRow, Form, Segments, Switch, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import { type Limits, limitsOf } from "@/lib/limits";
import { draftFrom, MAX_PORTS, parsePortRange, payloadFrom, type PortForwardDraft, portPresets, protocolLabel } from "@/lib/port-forwards";
import type { Node, PortForward, PortForwardPayload, PortProtocol } from "@/lib/types";

const protocols: PortProtocol[] = ["tcp", "udp", "tcp+udp"];

export function PortForm({
  id,
  item,
  preset,
  nodes,
  onSubmit
}: {
  id: string;
  item: PortForward | null;
  preset?: Partial<PortForwardDraft>;
  nodes: Node[];
  onSubmit: (payload: PortForwardPayload) => void;
}) {
  const [draft, setDraft] = useState<PortForwardDraft>(() => ({ ...draftFrom(item), ...preset }));
  const [template, setTemplate] = useState<string | null>(null);
  const [checked, setChecked] = useState(false);
  const [warning, setWarning] = useState<(OwnRefusal & { payload: PortForwardPayload }) | null>(null);
  const update = (next: Partial<PortForwardDraft>) => setDraft((current) => ({ ...current, ...next }));

  const changeLimits = (next: Partial<Limits>) => setDraft((current) => ({ ...current, limits: { ...current.limits, ...next } }));

  const range = parsePortRange(draft.ports);
  const errors = {
    name: draft.name.trim().length < 2 ? "At least 2 characters" : null,
    ports: range ? null : `A port or a range of up to ${MAX_PORTS} ports`,
    host: draft.targetHost.trim() ? null : "Hostname or IP address",
    target: !draft.targetPort.trim() || parsePortRange(draft.targetPort)?.count === 1 ? null : "A single port"
  };

  const submit = async () => {
    const payload = payloadFrom(draft, item !== null);
    if (!payload || Object.values(errors).some(Boolean)) {
      setChecked(true);
      return;
    }
    const refused = await ownRefusal(limitsOf(item), draft.limits);
    if (refused) {
      setWarning({ ...refused, payload });
    } else {
      onSubmit(payload);
    }
  };

  return (
    <>
      <Form id={id} onSubmit={() => void submit()}>
        {item ? null : (
          <Select
            label="Template"
            value={template}
            clearLabel="None"
            options={portPresets.map((entry) => ({ value: entry.label, label: entry.label }))}
            onChange={(label) => {
              const chosen = portPresets.find((entry) => entry.label === label);
              setTemplate(label);
              if (chosen) {
                update({ name: draft.name.trim() || chosen.label, protocol: chosen.protocol, ports: chosen.ports, targetPort: "" });
              }
            }}
          />
        )}
        <TextField label="Name" value={draft.name} onChange={(name) => update({ name })} error={checked && errors.name} />
        <Segments
          label="Protocol"
          value={draft.protocol}
          onChange={(protocol) => update({ protocol })}
          options={protocols.map((value) => ({ value, label: protocolLabel(value) }))}
        />
        <TextField
          label="Public port"
          placeholder="25565 or 2456-2457"
          value={draft.ports}
          onChange={(ports) => update({ ports })}
          error={checked && errors.ports}
        />
        <Select
          label="Runs on"
          value={draft.nodeID}
          clearLabel="This server"
          options={nodes.map((node) => ({ value: String(node.id), label: node.name }))}
          onChange={(nodeID) => update({ nodeID })}
        />
        <FieldRow>
          <TextField
            label="Target host"
            placeholder="192.168.1.20"
            value={draft.targetHost}
            onChange={(targetHost) => update({ targetHost })}
            error={checked && errors.host}
          />
          <TextField
            label="Target port"
            placeholder={range ? String(range.start) : "Same as public"}
            value={draft.targetPort}
            onChange={(targetPort) => update({ targetPort })}
            error={checked && errors.target}
          />
        </FieldRow>
        <LastRefusal refusal={item?.status.last_denied} limits={draft.limits} onChange={changeLimits} />
        <AccessLimits limits={draft.limits} onChange={changeLimits} />
        {draft.protocol === "udp" ? null : (
          <Switch
            label="Send PROXY protocol v2"
            hint="TCP only, the target has to expect it"
            checked={draft.proxyProtocol}
            onChange={(proxyProtocol) => update({ proxyProtocol })}
          />
        )}
        <Switch label="Stays open during a lockdown" checked={draft.staysOpen} onChange={(staysOpen) => update({ staysOpen })} />
      </Form>
      <ConfirmDialog
        open={warning !== null}
        onClose={() => setWarning(null)}
        onConfirm={() => {
          if (warning) onSubmit(warning.payload);
          setWarning(null);
        }}
        title={warning?.title}
        confirmLabel={warning?.confirm}
      >
        <p>{warning?.text}</p>
      </ConfirmDialog>
    </>
  );
}
