"use client";

import { useState } from "react";

import { WhoFields } from "@/components/access/who-fields";
import { Form } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import { type AccessDraft, accessPayload, accessProblem, authPolicyOf } from "@/lib/service-access";
import { serviceTemplates } from "@/lib/service-templates";
import type { Domain, Group, Node } from "@/lib/types";
import { type AddressDraft, AddressFields, addressProblem } from "./address-fields";
import { joinTarget, targetProblem } from "./service-state";
import { type TargetDraft, TargetFields } from "./target-fields";

const slug = (name: string) => name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

export function NewServiceForm({
  id,
  domains,
  nodes,
  groups,
  onSubmit
}: {
  id: string;
  domains: Domain[];
  nodes: Node[];
  groups: Group[];
  onSubmit: (payload: Record<string, unknown>) => void;
}) {
  const [template, setTemplate] = useState<string | null>(null);
  const [address, setAddress] = useState<AddressDraft>({
    name: "",
    subdomain: "",
    domainID: domains.length === 1 ? String(domains[0].id) : null,
    path: "/",
    loginHosts: []
  });
  const [target, setTarget] = useState<TargetDraft>({ scheme: "http", host: "", port: "", path: "", nodeID: null, passHost: false, skipVerify: false });
  const [access, setAccess] = useState<AccessDraft>({ who: "account", sso: false, members: [], pin: "", hint: "", emails: [], certificate: "" });
  const [checked, setChecked] = useState(false);

  const accessProblems = accessProblem(access, false);

  const choose = (name: string | null) => {
    const chosen = serviceTemplates.find((item) => item.name === name);
    setTemplate(name);
    if (!chosen) return;
    setAddress((current) => ({ ...current, name: chosen.name, subdomain: current.subdomain || slug(chosen.name) }));
    setTarget((current) => ({ ...current, port: String(chosen.port), scheme: chosen.scheme }));
    setAccess((current) => ({
      ...current,
      who: chosen.adminOnly ? "members" : chosen.public ? "public" : "account",
      members: chosen.adminOnly ? ["role:admin"] : []
    }));
  };

  const submit = () => {
    const problems = [...Object.values(addressProblem(address)), ...Object.values(targetProblem(target)), ...Object.values(accessProblems)];
    if (problems.some(Boolean)) {
      setChecked(true);
      return;
    }
    const { policy, method, config } = accessPayload(access);
    onSubmit({
      name: address.name.trim(),
      domain_id: Number(address.domainID),
      subdomain: address.subdomain.trim(),
      path: address.path.trim() || "/",
      login_hosts: address.loginHosts,
      target_url: joinTarget(target),
      tls_mode: "offload",
      upstream_skip_verify: target.scheme === "https" && target.skipVerify,
      access_policy: policy,
      auth_policy: authPolicyOf(policy),
      access_method: method,
      access_method_config: config,
      ...(target.nodeID ? { node_id: Number(target.nodeID) } : { clear_node_id: true })
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <Select
        label="App"
        value={template}
        clearLabel="Something else"
        options={serviceTemplates.map((item) => ({ value: item.name, label: item.name }))}
        onChange={choose}
      />
      <AddressFields draft={address} onChange={(next) => setAddress({ ...address, ...next })} domains={domains} checked={checked} />
      <TargetFields draft={target} onChange={(next) => setTarget({ ...target, ...next })} nodes={nodes} checked={checked} short />
      <WhoFields draft={access} onChange={(next) => setAccess({ ...access, ...next })} groups={groups} errors={checked ? accessProblems : {}} />
    </Form>
  );
}
