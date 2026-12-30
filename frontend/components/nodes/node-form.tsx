"use client";

import { useState } from "react";

import { parseSubnet, subnetsOf } from "@/components/nodes/nodes";
import { FieldRow, Form, TextArea, TextField } from "@/components/ui/field";
import { Select, TagsField } from "@/components/ui/select";
import { hasDate } from "@/lib/format";
import type { Node } from "@/lib/types";

export interface NodeChanges {
  name: string;
  description: string;
  advertised_subnets: string;
  heartbeat_auth_mode: string;
  mtls_cert_sha256?: string;
  status?: string;
  version?: string;
}

export function NodeForm({ id, node, onSubmit }: { id: string; node: Node; onSubmit: (changes: NodeChanges) => void }) {
  const [draft, setDraft] = useState({
    name: node.name,
    description: node.description,
    auth: node.heartbeat_auth_mode === "mtls" ? "mtls" : "token",
    fingerprint: node.mtls_cert_sha256,
    status: node.status,
    version: node.version
  });
  const [subnets, setSubnets] = useState(() => subnetsOf(node));
  const [checked, setChecked] = useState(false);
  const update = (next: Partial<typeof draft>) => setDraft((current) => ({ ...current, ...next }));

  const reportsItself = hasDate(node.last_heartbeat_at);
  const mtls = draft.auth === "mtls";
  const fingerprint = draft.fingerprint.replace(/[\s:]/g, "").toLowerCase();
  const errors = {
    name: draft.name.trim().length < 2 ? "At least 2 characters" : null,
    fingerprint: mtls && !/^[0-9a-f]{64}$/.test(fingerprint) ? "64 hexadecimal characters" : null
  };

  const submit = () => {
    if (errors.name || errors.fingerprint) {
      setChecked(true);
      return;
    }
    onSubmit({
      name: draft.name.trim(),
      description: draft.description.trim(),
      advertised_subnets: subnets.join(","),
      heartbeat_auth_mode: draft.auth,
      ...(mtls ? { mtls_cert_sha256: fingerprint } : {}),
      ...(reportsItself ? {} : { status: draft.status, version: draft.version.trim() })
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField label="Name" value={draft.name} onChange={(name) => update({ name })} error={checked && errors.name} />
      <TextArea label="Description" rows={3} value={draft.description} onChange={(description) => update({ description })} />
      <TagsField
        label="Subnets"
        hint="Local networks that services and devices can reach through this node"
        placeholder="192.168.1.0/24"
        values={subnets}
        onChange={setSubnets}
        parse={parseSubnet}
      />
      {reportsItself ? null : (
        <FieldRow>
          <Select
            label="Status"
            value={draft.status}
            options={[
              { value: "unknown", label: "Unknown" },
              { value: "online", label: "Online" },
              { value: "offline", label: "Offline" }
            ]}
            onChange={(status) => update({ status: status ?? "unknown" })}
          />
          <TextField label="Version" value={draft.version} onChange={(version) => update({ version })} maxLength={64} />
        </FieldRow>
      )}
      <Select
        label="Signs in with"
        value={draft.auth}
        options={[
          { value: "token", label: "Token" },
          { value: "mtls", label: "Client certificate" }
        ]}
        onChange={(auth) => update({ auth: auth ?? "token" })}
      />
      {mtls ? (
        <TextField
          label="Certificate fingerprint"
          placeholder="SHA-256"
          mono
          value={draft.fingerprint}
          onChange={(value) => update({ fingerprint: value })}
          error={checked && errors.fingerprint}
        />
      ) : null}
    </Form>
  );
}
