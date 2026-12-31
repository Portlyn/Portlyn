"use client";

import { useState } from "react";

import { OwnNetwork } from "@/components/access/network-fields";
import { useOwnNetwork } from "@/components/access/use-known-places";
import { Choices, Form, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { Select, TagsField } from "@/components/ui/select";
import { parseSource } from "@/lib/access-rules";
import type { NamedNetwork, Node } from "@/lib/types";
import { draftOfNetwork, kindLabels, networkPayload, networkProblems } from "./networks";

const kinds = (Object.keys(kindLabels) as Array<NamedNetwork["kind"]>).map((value) => ({ value, label: kindLabels[value] }));

const parseAddress = (raw: string) => (raw.trim().startsWith("!") ? { error: `${raw.trim()} is not an IP address or CIDR range` } : parseSource(raw));

export function NetworkForm({
  id,
  item,
  nodes,
  onSubmit
}: {
  id: string;
  item: NamedNetwork | null;
  nodes: Node[];
  onSubmit: (payload: ReturnType<typeof networkPayload>) => void;
}) {
  const [draft, setDraft] = useState(() => draftOfNetwork(item));
  const [checked, setChecked] = useState(false);
  const own = useOwnNetwork();
  const update = (next: Partial<typeof draft>) => setDraft((current) => ({ ...current, ...next }));
  const found = networkProblems(draft);
  const problems = checked ? found : {};

  const submit = () => {
    if (Object.keys(found).length > 0) {
      setChecked(true);
    } else {
      onSubmit(networkPayload(draft));
    }
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField label="Name" placeholder="Home" value={draft.name} onChange={(name) => update({ name })} error={problems.name} />
      <Choices label="Contains" value={draft.kind} onChange={(kind) => update({ kind })} options={kinds} />
      {draft.kind === "addresses" ? (
        <>
          <TagsField
            label="Addresses"
            placeholder="192.168.1.0/24"
            values={draft.addresses}
            onChange={(addresses) => update({ addresses })}
            parse={parseAddress}
            action={<OwnNetwork network={own} values={draft.addresses} onChange={(addresses) => update({ addresses })} />}
          />
          {problems.addresses ? <span role="alert">{problems.addresses}</span> : null}
        </>
      ) : null}
      {draft.kind === "node" ? (
        <Select
          label="Node"
          value={draft.nodeID}
          onChange={(nodeID) => update({ nodeID })}
          options={nodes.map((node) => ({ value: String(node.id), label: node.name }))}
          placeholder={nodes.length ? "Choose" : "No nodes yet"}
          disabled={nodes.length === 0}
          error={problems.node}
        />
      ) : null}
      {item?.kind === "node" && draft.kind === "node" && item.shared_address ? (
        <Notice tone="warn">
          The provider seems to give the IPv4 address of {item.node_name} to other customers too. They count as {item.name}.
        </Notice>
      ) : null}
    </Form>
  );
}
