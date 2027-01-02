"use client";

import { useState } from "react";

import { AccessLimits } from "@/components/access/access-limits";
import { type OwnRefusal, ownRefusal } from "@/components/access/own-access";
import { LastRefusal } from "@/components/ports/last-refusal";
import { MissingLines } from "@/components/ports/missing-lines";
import { StartPageFields } from "@/components/ports/start-page-fields";
import { ConfirmDialog } from "@/components/ui/dialog";
import { FieldRow, Form, Segments, Switch, TextField } from "@/components/ui/field";
import { More } from "@/components/ui/more";
import { Notice } from "@/components/ui/notice";
import { Select } from "@/components/ui/select";
import { type Game, sidePorts } from "@/lib/games";
import { type Limits, limitsOf, sameLimits } from "@/lib/limits";
import {
  draftFrom,
  formatPortRange,
  MAX_PORTS,
  MINECRAFT,
  parsePortRange,
  payloadsFrom,
  type PortForwardDraft,
  protocolLabel
} from "@/lib/port-forwards";
import { startPageError } from "@/lib/start-page";
import type { Node, PortForward, PortForwardPayload, PortProtocol } from "@/lib/types";

const protocols: PortProtocol[] = ["tcp", "udp", "tcp+udp"];

export function PortForm({
  id,
  item,
  preset,
  nodes,
  games,
  onSubmit
}: {
  id: string;
  item: PortForward | null;
  preset?: Partial<PortForwardDraft>;
  nodes: Node[];
  games: Game[];
  onSubmit: (payloads: PortForwardPayload[]) => void;
}) {
  const [draft, setDraft] = useState<PortForwardDraft>(() => ({ ...draftFrom(item), ...preset }));
  const [detailed] = useState(!sameLimits(draft.limits, limitsOf()) || Boolean(draft.proxyProtocol) || draft.staysOpen);
  const [checked, setChecked] = useState(false);
  const [warning, setWarning] = useState<(OwnRefusal & { payloads: PortForwardPayload[] }) | null>(null);
  const update = (next: Partial<PortForwardDraft>) => setDraft((current) => ({ ...current, ...next }));

  const changeLimits = (next: Partial<Limits>) => setDraft((current) => ({ ...current, limits: { ...current.limits, ...next } }));

  const range = parsePortRange(draft.ports);
  const game = games.find((entry) => entry.id === draft.game);
  const others = game && !item ? sidePorts(game) : [];
  const errors = {
    name: draft.name.trim().length < 2 ? "At least 2 characters" : null,
    ports: range ? null : `A port or a range of up to ${MAX_PORTS} ports`,
    host: draft.targetHost.trim() ? null : "Hostname or IP address",
    target: !draft.targetPort.trim() || parsePortRange(draft.targetPort)?.count === 1 ? null : "A single port",
    startPage: startPageError(draft.startPage)
  };

  const submit = async () => {
    const payloads = payloadsFrom(draft, games, item !== null);
    if (!payloads || Object.values(errors).some(Boolean)) {
      setChecked(true);
      return;
    }
    const refused = await ownRefusal(limitsOf(item), draft.limits);
    if (refused) {
      setWarning({ ...refused, payloads });
    } else {
      onSubmit(payloads);
    }
  };

  return (
    <>
      <Form id={id} onSubmit={() => void submit()}>
        {item?.status.error ? <Notice>{item.status.error}</Notice> : null}
        <MissingLines lines={item?.status.unpublished} />
        <Select
          label="Game"
          value={draft.game}
          clearLabel="None"
          options={games.map((entry) => ({ value: entry.id, label: entry.name }))}
          onChange={(id) => {
            const chosen = games.find((entry) => entry.id === id);
            if (!chosen || item) {
              update({ game: id });
              return;
            }
            const { protocol, first, count } = chosen.ports[0];
            const named = draft.name.trim() && draft.name !== game?.name;
            update({ game: id, name: named ? draft.name : chosen.name, protocol, ports: formatPortRange(first, count), targetPort: "" });
          }}
        />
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
          hint={
            others.length > 0
              ? `Also opens ${others.map((ports) => `${formatPortRange(ports.first, ports.count)} ${protocolLabel(ports.protocol)}`).join(", ")}`
              : undefined
          }
          value={draft.ports}
          onChange={(ports) => update({ ports })}
          error={checked && errors.ports}
        />
        {draft.game === MINECRAFT ? (
          <TextField
            label="Host name"
            placeholder="mc.example.com"
            hint="Only to share the port with other Minecraft servers"
            value={draft.hostname}
            onChange={(hostname) => update({ hostname })}
          />
        ) : null}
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
        {/* Ports beside the one players type never appear there. */}
        {item && !item.address ? null : (
          <StartPageFields draft={draft.startPage} onChange={(startPage) => update({ startPage })} error={checked && errors.startPage} />
        )}
        {item?.join_required || draft.startPage.mode !== "" ? (
          <Switch
            label="Only friends who joined"
            checked={draft.joinRequired ?? false}
            onChange={(joinRequired) => update({ joinRequired })}
          />
        ) : null}
        <More open={detailed}>
          <AccessLimits limits={draft.limits} onChange={changeLimits} />
          {draft.protocol === "udp" ? null : (
            <Select
              label="PROXY protocol"
              hint="Tells the server the real address, the server has to expect it"
              value={draft.proxyProtocol}
              clearLabel="Off"
              options={[
                { value: "1", label: "Version 1" },
                { value: "2", label: "Version 2" }
              ]}
              onChange={(version) => update({ proxyProtocol: version as PortForwardDraft["proxyProtocol"] })}
            />
          )}
          <Switch label="Stays open during a lockdown" checked={draft.staysOpen} onChange={(staysOpen) => update({ staysOpen })} />
        </More>
      </Form>
      <ConfirmDialog
        open={warning !== null}
        onClose={() => setWarning(null)}
        onConfirm={() => {
          if (warning) onSubmit(warning.payloads);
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
