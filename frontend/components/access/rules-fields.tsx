"use client";

import { IconArrowDown, IconArrowUp, IconPlus, IconTrash } from "@tabler/icons-react";

import { DatabaseSwitch, databaseUsable } from "@/components/access/database-switch";
import { OwnNetwork } from "@/components/access/network-fields";
import { PlacesField } from "@/components/access/places-field";
import { useCountryDatabase } from "@/components/access/use-country-database";
import { useKnownPlaces } from "@/components/access/use-known-places";
import { Button } from "@/components/ui/button";
import { Segments, TextField } from "@/components/ui/field";
import { Select, TagsField } from "@/components/ui/select";
import { parsePath } from "@/lib/access-rules";
import { joinSources, methodsFor, operatorsIn, type Requests, requestsOf, ruleSentence, splitSources } from "@/lib/places";
import type { AccessRule, AccessRuleAction } from "@/lib/types";
import styles from "./rules.module.css";

const actions: Array<{ value: AccessRuleAction; label: string }> = [
  { value: "allow", label: "Let in" },
  { value: "authenticate", label: "Ask to sign in" },
  { value: "deny", label: "Refuse" }
];

const requests: Array<{ value: Requests; label: string }> = [
  { value: "any", label: "Any" },
  { value: "read", label: "Only reading" },
  { value: "change", label: "Only changes" }
];

export const newRule = (): AccessRule => ({ name: "", action: "authenticate", sources: [], paths: [] });

/** Drops the spaces around notes and rules without a method list, as the API stores them. */
export function cleanRules(rules: AccessRule[]) {
  return rules.map(({ methods, ...rule }) => ({ ...rule, name: rule.name.trim(), ...(methods?.length ? { methods } : {}) }));
}

export function RulesFields({ rules, onChange }: { rules: AccessRule[]; onChange: (rules: AccessRule[]) => void }) {
  const known = useKnownPlaces(operatorsIn(rules));
  const country = useCountryDatabase();
  const placed = rules.some((rule) => rule.sources.some((source) => /^!?(country|as):/.test(source)));
  const change = (index: number, patch: Partial<AccessRule>) =>
    onChange(rules.map((rule, position) => (position === index ? { ...rule, ...patch } : rule)));
  const move = (index: number, offset: number) => {
    const next = [...rules];
    [next[index], next[index + offset]] = [next[index + offset], next[index]];
    onChange(next);
  };

  return (
    <>
      <DatabaseSwitch country={country} needed={placed} />
      {rules.map((rule, index) => {
        const { from, except } = splitSources(rule.sources);
        const kind = requestsOf(rule);
        const everywhere = databaseUsable(country) || placed;
        return (
          <div key={index} className={styles.card} role="group" aria-label={`Rule ${index + 1}`}>
            <strong className={styles.sentence}>{ruleSentence(rule, known.names)}</strong>
            <Segments label="Action" value={rule.action} onChange={(action) => change(index, { action })} options={actions} />
            <PlacesField
              label="From"
              placeholder="Everywhere"
              values={from}
              onChange={(next) => change(index, { sources: joinSources(next, except) })}
              known={known}
              everywhere={everywhere}
              action={<OwnNetwork network={known.own} values={from} onChange={(next) => change(index, { sources: joinSources(next, except) })} />}
            />
            <PlacesField
              label="Except from"
              placeholder="Nowhere"
              values={except}
              onChange={(next) => change(index, { sources: joinSources(from, next) })}
              known={known}
              everywhere={everywhere}
            />
            <TagsField
              label="On paths"
              placeholder="Any"
              hint="/admin includes everything below, * stands for one part, /$ is only the start page"
              values={rule.paths}
              onChange={(paths) => change(index, { paths })}
              parse={parsePath}
            />
            <Select
              label="Requests"
              value={kind}
              options={kind === "own" ? [...requests, { value: "own", label: `Only ${rule.methods?.join(", ")}` }] : requests}
              onChange={(value) => change(index, { methods: methodsFor((value ?? "any") as Requests, rule) })}
            />
            <TextField label="Note" placeholder="None" value={rule.name} onChange={(name) => change(index, { name })} />
            <div className={styles.foot}>
              <Button variant="quiet" iconOnly aria-label="Move up" disabled={index === 0} onClick={() => move(index, -1)}>
                <IconArrowUp />
              </Button>
              <Button variant="quiet" iconOnly aria-label="Move down" disabled={index === rules.length - 1} onClick={() => move(index, 1)}>
                <IconArrowDown />
              </Button>
              <Button variant="quiet" onClick={() => onChange(rules.filter((_, position) => position !== index))}>
                <IconTrash />
                Remove
              </Button>
            </div>
          </div>
        );
      })}
      <Button onClick={() => onChange([...rules, newRule()])}>
        <IconPlus />
        Add rule
      </Button>
    </>
  );
}
