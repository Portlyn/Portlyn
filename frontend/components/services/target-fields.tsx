"use client";

import { FieldRow, Segments, Switch, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import type { Node } from "@/lib/types";
import { MACField } from "./mac-field";
import { isTerminal, type TargetParts, targetProblem, usualPorts } from "./service-state";

export interface TargetDraft extends TargetParts {
  nodeID: string | null;
  mac: string;
  passHost: boolean;
  skipVerify: boolean;
}

export function TargetFields({
  draft,
  onChange,
  nodes,
  checked,
  short,
  locked
}: {
  draft: TargetDraft;
  onChange: (next: Partial<TargetDraft>) => void;
  nodes: Node[];
  checked: boolean;
  /** Leaves out what hardly anyone needs when creating a service. */
  short?: boolean;
  /** Leaves out what the labels of a container decide. */
  locked?: boolean;
}) {
  const problems = targetProblem(draft);
  const reachable = nodes.filter((node) => node.wg_tunnel_ip || String(node.id) === draft.nodeID);
  const terminal = isTerminal(draft.scheme);
  const certificate =
    draft.scheme === "https" ? (
      <Switch
        label="Accept any certificate"
        hint={draft.skipVerify ? "Others in the network of the target could read along" : "For targets with a self-signed certificate"}
        checked={draft.skipVerify}
        onChange={(skipVerify) => onChange({ skipVerify })}
      />
    ) : null;
  const details = (
    <>
      <MACField value={draft.mac} onChange={(mac) => onChange({ mac })} host={draft.host} nodeID={draft.nodeID} error={checked && problems.mac} />
      {terminal ? null : (
        <Switch
          label="Pass on the public host name"
          hint="For apps that build links from it or serve several sites"
          checked={draft.passHost}
          onChange={(passHost) => onChange({ passHost })}
        />
      )}
    </>
  );
  if (locked) {
    return (
      <>
        {certificate}
        {details}
      </>
    );
  }
  return (
    <>
      {reachable.length > 0 ? (
        <Select
          label="Runs on"
          value={draft.nodeID}
          clearLabel="This server or its network"
          options={reachable.map((node) => ({ value: String(node.id), label: node.name }))}
          onChange={(nodeID) => onChange({ nodeID })}
        />
      ) : null}
      <FieldRow>
        <TextField
          label="Host"
          placeholder="192.168.1.20"
          value={draft.host}
          onChange={(host) => onChange({ host })}
          error={checked && problems.host}
          hint={draft.nodeID ? "As the node sees it, often 127.0.0.1" : undefined}
          autoCapitalize="none"
          spellCheck={false}
        />
        <TextField
          label="Port"
          placeholder={usualPorts[draft.scheme]}
          inputMode="numeric"
          value={draft.port}
          onChange={(port) => onChange({ port })}
          error={checked && problems.port}
        />
      </FieldRow>
      {terminal ? null : (
        <Segments
          label="Protocol"
          value={draft.scheme}
          onChange={(scheme) => onChange({ scheme })}
          options={[
            { value: "http", label: "HTTP" },
            { value: "https", label: "HTTPS" }
          ]}
        />
      )}
      {certificate}
      {short ? null : (
        <>
          {terminal ? null : <TextField label="Path on the target" placeholder="/" value={draft.path} onChange={(path) => onChange({ path })} />}
          {details}
        </>
      )}
    </>
  );
}
