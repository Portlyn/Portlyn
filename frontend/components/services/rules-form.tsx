"use client";

import { IconArrowDown, IconArrowUp, IconPlus, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { OwnNetwork, useOwnNetwork } from "@/components/access/network-fields";
import { Button } from "@/components/ui/button";
import { Form, Segments, TextField } from "@/components/ui/field";
import { TagsField } from "@/components/ui/select";
import { parsePath, parseSource } from "@/lib/access-rules";
import type { AccessRule, AccessRuleAction } from "@/lib/types";
import styles from "./services.module.css";

export const ruleActions: Record<AccessRuleAction, string> = {
  allow: "Let in",
  authenticate: "Ask to sign in",
  deny: "Refuse"
};

export function RulesForm({ id, rules, onSubmit }: { id: string; rules: AccessRule[]; onSubmit: (rules: AccessRule[]) => void }) {
  const [draft, setDraft] = useState<AccessRule[]>(() => (rules.length > 0 ? rules : [{ name: "", action: "authenticate", sources: [], paths: [] }]));
  const network = useOwnNetwork();
  const change = (index: number, patch: Partial<AccessRule>) =>
    setDraft(draft.map((rule, position) => (position === index ? { ...rule, ...patch } : rule)));
  const move = (index: number, offset: number) => {
    const next = [...draft];
    [next[index], next[index + offset]] = [next[index + offset], next[index]];
    setDraft(next);
  };

  return (
    <Form id={id} onSubmit={() => onSubmit(draft.map((rule) => ({ ...rule, name: rule.name.trim() })))}>
      <p>The first rule that matches decides. Without a match the normal access applies.</p>
      {draft.map((rule, index) => (
        <div key={index} className={styles.card}>
          <Segments
            label="Action"
            value={rule.action}
            onChange={(action) => change(index, { action })}
            options={(Object.keys(ruleActions) as AccessRuleAction[]).map((value) => ({ value, label: ruleActions[value] }))}
          />
          <TagsField
            label="From networks"
            placeholder="Any"
            hint="! in front excludes a network"
            values={rule.sources}
            onChange={(sources) => change(index, { sources })}
            parse={parseSource}
            action={<OwnNetwork network={network} values={rule.sources} onChange={(sources) => change(index, { sources })} />}
          />
          <TagsField
            label="On paths"
            placeholder="Any"
            hint="/admin includes everything below, * stands for one part, /$ is only the start page"
            values={rule.paths}
            onChange={(paths) => change(index, { paths })}
            parse={parsePath}
          />
          <TextField label="Note" placeholder="None" value={rule.name} onChange={(name) => change(index, { name })} />
          <div className={styles.cardFoot}>
            <Button variant="quiet" iconOnly aria-label="Move up" disabled={index === 0} onClick={() => move(index, -1)}>
              <IconArrowUp />
            </Button>
            <Button variant="quiet" iconOnly aria-label="Move down" disabled={index === draft.length - 1} onClick={() => move(index, 1)}>
              <IconArrowDown />
            </Button>
            <Button variant="quiet" onClick={() => setDraft(draft.filter((_, position) => position !== index))}>
              <IconTrash />
              Remove
            </Button>
          </div>
        </div>
      ))}
      <Button onClick={() => setDraft([...draft, { name: "", action: "authenticate", sources: [], paths: [] }])}>
        <IconPlus />
        Add rule
      </Button>
    </Form>
  );
}
