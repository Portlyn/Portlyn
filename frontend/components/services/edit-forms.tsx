"use client";

import { useState } from "react";

import { Form } from "@/components/ui/field";
import type { Domain, Node, Service } from "@/lib/types";
import { type AddressDraft, AddressFields, addressProblem } from "./address-fields";
import { isTerminal, joinTarget, splitTarget, targetProblem } from "./service-state";
import { type TargetDraft, TargetFields } from "./target-fields";

type Save = (payload: Record<string, unknown>) => void;

export function AddressForm({ id, service, domains, onSubmit }: { id: string; service: Service; domains: Domain[]; onSubmit: Save }) {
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
    onSubmit({
      name: draft.name.trim(),
      domain_id: Number(draft.domainID),
      subdomain: draft.subdomain.trim(),
      path: draft.path.trim() || "/",
      login_hosts: draft.subdomain.trim().startsWith("*") ? draft.loginHosts : []
    });
  };
  return (
    <Form id={id} onSubmit={submit}>
      <AddressFields draft={draft} onChange={(next) => setDraft({ ...draft, ...next })} domains={domains} checked={checked} noPath={isTerminal(service.kind)} />
    </Form>
  );
}

export function TargetForm({ id, service, nodes, onSubmit }: { id: string; service: Service; nodes: Node[]; onSubmit: Save }) {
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
      target_url: joinTarget(draft),
      pass_host_header: draft.passHost,
      upstream_skip_verify: draft.scheme === "https" && draft.skipVerify,
      ...(draft.nodeID ? { node_id: Number(draft.nodeID) } : { clear_node_id: true })
    });
  };
  return (
    <Form id={id} onSubmit={submit}>
      <TargetFields draft={draft} onChange={(next) => setDraft({ ...draft, ...next })} nodes={nodes} checked={checked} />
    </Form>
  );
}
