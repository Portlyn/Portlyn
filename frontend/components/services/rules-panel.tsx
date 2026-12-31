"use client";

import { Button } from "@/components/ui/button";
import { Panel, PanelHead } from "@/components/ui/panel";
import type { AccessRule } from "@/lib/types";
import { ruleActions } from "./rules-form";
import styles from "./services.module.css";

function shorten(paths: string[]) {
  return paths.length > 6 ? `${paths.slice(0, 4).join(", ")} and ${paths.length - 4} more` : paths.join(", ");
}

function describe(rule: AccessRule) {
  const where = rule.paths.length ? shorten(rule.paths) : "every path";
  const from = rule.sources.length ? rule.sources.join(", ") : "everywhere";
  return `${where} from ${from}`;
}

export function RulesPanel({ rules, onEdit }: { rules: AccessRule[]; onEdit: () => void }) {
  return (
    <Panel>
      <PanelHead title="Rules" note={rules.length === 0 ? "none" : undefined}>
        <Button onClick={onEdit}>{rules.length === 0 ? "Add" : "Edit"}</Button>
      </PanelHead>
      {rules.map((rule, index) => (
        <div key={index} className={styles.rule}>
          {ruleActions[rule.action]} <span>{describe(rule)}</span>
          {rule.name ? <small>{rule.name}</small> : null}
        </div>
      ))}
    </Panel>
  );
}
