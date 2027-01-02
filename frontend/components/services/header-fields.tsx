"use client";

import { IconPlus, IconTrash } from "@tabler/icons-react";

import { Button } from "@/components/ui/button";
import { Segments, TextField } from "@/components/ui/field";
import { type HeaderRule, headerProblem } from "@/lib/service-delivery";
import styles from "./services.module.css";

export function HeaderFields({
  legend,
  rules,
  onChange,
  forApp,
  checked
}: {
  legend: string;
  rules: HeaderRule[];
  onChange: (rules: HeaderRule[]) => void;
  forApp: boolean;
  checked: boolean;
}) {
  const change = (index: number, patch: Partial<HeaderRule>) =>
    onChange(rules.map((rule, position) => (position === index ? { ...rule, ...patch } : rule)));
  const firstSet = rules.findIndex((rule) => !rule.remove);
  return (
    <fieldset className={styles.group}>
      <legend>{legend}</legend>
      {rules.map((rule, index) => {
        const problems = checked ? headerProblem(rule, rules.slice(0, index), forApp) : {};
        return (
          <div key={index} className={styles.card}>
            <div className={styles.cardHead}>
              <Segments
                label="Action"
                value={rule.remove ? "remove" : "set"}
                onChange={(action) => change(index, { remove: action === "remove" })}
                options={[
                  { value: "set", label: "Set" },
                  { value: "remove", label: "Take out" }
                ]}
              />
              <Button
                variant="quiet"
                iconOnly
                aria-label={`Delete ${rule.name || "this entry"}`}
                onClick={() => onChange(rules.filter((_, position) => position !== index))}
              >
                <IconTrash />
              </Button>
            </div>
            <TextField
              label="Name"
              placeholder="X-Example"
              value={rule.name}
              onChange={(name) => change(index, { name })}
              error={problems.name}
              autoCapitalize="none"
              spellCheck={false}
            />
            {rule.remove ? null : (
              <TextField
                label="Value"
                placeholder={rule.hidden ? "Unchanged" : ""}
                hint={index === firstSet ? "Can contain {host}, {client_ip} and {user_email}" : undefined}
                value={rule.value}
                onChange={(value) => change(index, { value })}
                error={problems.value}
                autoCapitalize="none"
                spellCheck={false}
              />
            )}
          </div>
        );
      })}
      <Button onClick={() => onChange([...rules, { name: "", value: "", remove: false }])}>
        <IconPlus />
        Add header
      </Button>
    </fieldset>
  );
}
