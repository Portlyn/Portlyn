import { IconCheck } from "@tabler/icons-react";

import { IconTile } from "@/components/ui/app-icon";
import { LinkButton } from "@/components/ui/button";
import { Panel, PanelHead } from "@/components/ui/panel";
import styles from "./overview.module.css";

/** Shown until the first service exists. */
export function FirstSteps({ domains }: { domains: number }) {
  const steps = [
    { title: "Add a domain", text: "The name your services are found under", href: "/domains?new", done: domains > 0 },
    { title: "Publish a service", text: "An address, a target and who gets in", href: "/services?new", done: false }
  ];
  const next = steps.findIndex((step) => !step.done);
  return (
    <Panel>
      <PanelHead title="First steps" />
      {steps.map((step, index) => (
        <div key={step.title} className={styles.item}>
          <IconTile>{step.done ? <IconCheck /> : index + 1}</IconTile>
          <div>
            <strong>{step.title}</strong>
            <span>{step.text}</span>
          </div>
          {index === next ? (
            <LinkButton href={step.href} variant="primary">
              Start
            </LinkButton>
          ) : null}
        </div>
      ))}
    </Panel>
  );
}
