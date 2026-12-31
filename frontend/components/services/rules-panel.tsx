"use client";

import { usePlaceNames } from "@/components/access/use-known-places";
import { Button } from "@/components/ui/button";
import { Panel, PanelHead } from "@/components/ui/panel";
import { operatorsIn, ruleSentence } from "@/lib/places";
import { inheritedGroup } from "@/lib/service-access";
import type { Service } from "@/lib/types";
import styles from "./services.module.css";

/** The own rules come first, then those of the service group the access is taken from. */
export function RulesPanel({ service, onEdit }: { service: Service; onEdit: () => void }) {
  const own = service.access_rules ?? [];
  const group = inheritedGroup(service);
  const shared = group?.access_rules ?? [];
  const rules = [...own.map((rule) => ({ rule, from: "" })), ...shared.map((rule) => ({ rule, from: group?.name ?? "" }))];
  const names = usePlaceNames(operatorsIn([...own, ...shared]));
  return (
    <Panel>
      <PanelHead title="Rules" note={rules.length === 0 ? "none" : undefined}>
        <Button onClick={onEdit}>{own.length === 0 ? "Add" : "Edit"}</Button>
      </PanelHead>
      {rules.map(({ rule, from }, index) => (
        <div key={index} className={styles.rule}>
          {ruleSentence(rule, names)}
          {rule.name || from ? <small>{[rule.name, from && `Set in ${from}`].filter(Boolean).join(", ")}</small> : null}
        </div>
      ))}
    </Panel>
  );
}
