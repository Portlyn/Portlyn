"use client";

import { useState } from "react";

import { Form, TextField } from "@/components/ui/field";
import type { Domain, Node, Service } from "@/lib/types";
import { type AddressDraft, AddressFields, addressProblem } from "./address-fields";
import { joinTarget, splitTarget, targetProblem } from "./service-state";
import { type TargetDraft, TargetFields } from "./target-fields";

function targetPlace(draft: TargetDraft) {
  return {
    target_url: joinTarget(draft),
    ...(draft.nodeID ? { node_id: Number(draft.nodeID) } : { clear_node_id: true })
  };
}

type Save = (payload: Record<string, unknown>) => void;

export function AddressForm({
  id,
  service,
  domains,
  locked,
  onSubmit
}: {
  id: string;
  service: Service;
  domains: Domain[];
  /** Only the name can be changed, the labels of a container decide the rest. */
  locked?: boolean;
  onSubmit: Save;
}) {
  const [draft, setDraft] = useState<AddressDraft>({
    name: service.name,
    subdomain: service.subdomain ?? "",
    domainID: String(service.domain_id),
    path: service.path,
    loginHosts: service.login_hosts ?? []
  });
  const [checked, setChecked] = useState(false);
  const submit = () => {
    if (Object.values(addressProblem(draft)).some(Boolean)) {
      setChecked(true);
      return;
    }
    if (locked) {
      onSubmit({ name: draft.name.trim() });
      return;
    }
    onSubmit({
      name: draft.name.trim(),
      domain_id: Number(draft.domainID),
      subdomain: draft.subdomain.trim(),
      path: draft.path.trim() || "/",
      login_hosts: draft.subdomain.trim().startsWith("*") ? draft.loginHosts : []
    });
  };
  if (locked) {
    return (
      <Form id={id} onSubmit={submit}>
        <TextField label="Name" value={draft.name} onChange={(name) => setDraft({ ...draft, name })} error={checked && addressProblem(draft).name} />
      </Form>
    );
  }
  return (
    <Form id={id} onSubmit={submit}>
      <AddressFields draft={draft} onChange={(next) => setDraft({ ...draft, ...next })} domains={domains} checked={checked} />
    </Form>
  );
}

export function TargetForm({
  id,
  service,
  nodes,
  locked,
  onSubmit
}: {
  id: string;
  service: Service;
  nodes: Node[];
  /** The labels of a container decide where the target is. */
  locked?: boolean;
  onSubmit: Save;
}) {
  const [draft, setDraft] = useState<TargetDraft>({
    ...splitTarget(service.target_url),
    nodeID: service.node_id ? String(service.node_id) : null,
    passHost: service.pass_host_header,
    skipVerify: service.upstream_skip_verify
  });
  const [checked, setChecked] = useState(false);
  const submit = () => {
    if (Object.values(targetProblem(draft)).some(Boolean)) {
      setChecked(true);
      return;
    }
    onSubmit({
      pass_host_header: draft.passHost,
      upstream_skip_verify: draft.scheme === "https" && draft.skipVerify,
      ...(locked ? {} : targetPlace(draft))
    });
  };
  return (
    <Form id={id} onSubmit={submit}>
      <TargetFields draft={draft} onChange={(next) => setDraft({ ...draft, ...next })} nodes={nodes} checked={checked} locked={locked} />
    </Form>
  );
}
