"use client";

import { useState } from "react";

import { cleanRules, RulesFields } from "@/components/access/rules-fields";
import { WhoFields } from "@/components/access/who-fields";
import { Form, Switch, TextField } from "@/components/ui/field";
import { MultiSelect } from "@/components/ui/select";
import { accessPayload, accessProblem, draftOf, sourceOfGroup } from "@/lib/service-access";
import type { AccessMethod, AccessMethodConfig, AccessPolicy, AccessRule, Group, Service, ServiceGroup } from "@/lib/types";
import styles from "./services.module.css";

export interface GroupPayload {
  group: {
    name: string;
    description: string;
    service_ids: number[];
    default_access_policy: AccessPolicy;
    access_method: AccessMethod;
    access_method_config: AccessMethodConfig;
    access_rules: AccessRule[];
  };
  /** Services that give up their own access for the one of the group. */
  inherit: number[];
}

export function GroupForm({
  id,
  group,
  services,
  groups,
  onSubmit
}: {
  id: string;
  group: ServiceGroup | null;
  services: Service[];
  groups: Group[];
  onSubmit: (payload: GroupPayload) => void;
}) {
  const [name, setName] = useState(group?.name ?? "");
  const [description, setDescription] = useState(group?.description ?? "");
  const [members, setMembers] = useState((group?.services ?? []).map((service) => String(service.id)));
  const [draft, setDraft] = useState(() => draftOf(sourceOfGroup(group ?? {})));
  const [rules, setRules] = useState<AccessRule[]>(group?.access_rules ?? []);
  const [takeOver, setTakeOver] = useState(group === null);
  const [checked, setChecked] = useState(false);

  const own = services.filter((service) => members.includes(String(service.id)) && !service.use_group_policy);
  const pinExists = Boolean(group?.access_method_config?.pin_configured);
  const problems = accessProblem(draft, pinExists);
  const nameProblem = name.trim().length < 2 ? "At least 2 characters" : undefined;

  const submit = () => {
    if (nameProblem || Object.keys(problems).length > 0) {
      setChecked(true);
      return;
    }
    const { policy, method, config } = accessPayload(draft);
    onSubmit({
      group: {
        name: name.trim(),
        description: description.trim(),
        service_ids: members.map(Number),
        default_access_policy: policy,
        access_method: method,
        access_method_config: config,
        access_rules: cleanRules(rules)
      },
      inherit: takeOver ? own.map((service) => service.id) : []
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField label="Name" value={name} onChange={setName} error={checked && nameProblem} />
      <TextField label="Description" placeholder="None" value={description} onChange={setDescription} />
      <MultiSelect
        label="Services"
        placeholder="None"
        options={services.map((service) => ({ value: String(service.id), label: service.name }))}
        values={members}
        onChange={setMembers}
      />
      <WhoFields
        draft={draft}
        onChange={(next) => setDraft({ ...draft, ...next })}
        groups={groups}
        errors={checked ? problems : {}}
        pinExists={pinExists}
      />
      <fieldset className={styles.group}>
        <legend>Rules</legend>
        <RulesFields rules={rules} onChange={setRules} />
      </fieldset>
      {own.length > 0 ? (
        <Switch
          label="Replace the access set in the services"
          hint={own.map((service) => service.name).join(", ")}
          checked={takeOver}
          onChange={setTakeOver}
        />
      ) : null}
    </Form>
  );
}
