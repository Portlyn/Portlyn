"use client";

import { useState } from "react";

import { cleanRules, newRule, RulesFields } from "@/components/access/rules-fields";
import { Form } from "@/components/ui/field";
import type { AccessRule } from "@/lib/types";

export function RulesForm({ id, rules, onSubmit }: { id: string; rules: AccessRule[]; onSubmit: (rules: AccessRule[]) => void }) {
  const [draft, setDraft] = useState<AccessRule[]>(() => (rules.length > 0 ? rules : [newRule()]));
  return (
    <Form id={id} onSubmit={() => onSubmit(cleanRules(draft))}>
      <p>The first rule that matches decides. Without a match the normal access applies.</p>
      <RulesFields rules={draft} onChange={setDraft} />
    </Form>
  );
}
