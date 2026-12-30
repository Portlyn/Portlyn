import { type Asked, evaluate, type ExplainResponse } from "@/components/access-tester/checks";
import { EmptyRow } from "@/components/ui/empty";
import { Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import type { Service } from "@/lib/types";
import styles from "./tester.module.css";

export interface Outcome {
  service: Service;
  asked: Asked;
  response: ExplainResponse;
}

export function Result({ outcome }: { outcome: Outcome | null }) {
  if (!outcome) {
    return (
      <Panel>
        <PanelHead title="Result" />
        <EmptyRow>Shows which check lets a request through or stops it.</EmptyRow>
      </Panel>
    );
  }
  const { allowed, tone, text, checks } = evaluate(outcome.service, outcome.response, outcome.asked);
  return (
    <Panel>
      <PanelHead title={allowed ? "Allowed" : "Denied"} note={outcome.service.name} />
      <div className={styles.verdict}>
        <Status tone={tone}>{text}</Status>
      </div>
      <ul className={styles.checks}>
        {checks.map((check, index) => (
          <li key={index}>
            <Status tone={check.tone}>{check.label}</Status>
            <span>{check.text}</span>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
