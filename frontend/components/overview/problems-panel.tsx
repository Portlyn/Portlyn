import { IconAlertTriangle, IconCertificate, IconServer2, IconSettings, IconSitemap } from "@tabler/icons-react";
import type { ReactElement } from "react";

import { LockdownButton } from "@/components/lockdown/lockdown-button";
import type { Problem } from "@/components/system/problems";
import { AppIcon, IconTile } from "@/components/ui/app-icon";
import { LinkButton } from "@/components/ui/button";
import { EmptyRow } from "@/components/ui/empty";
import { Panel, PanelHead } from "@/components/ui/panel";
import type { Service } from "@/lib/types";
import styles from "./overview.module.css";

const icons: Record<string, ReactElement> = {
  Certificate: <IconCertificate />,
  Node: <IconSitemap />,
  Settings: <IconSettings />,
  Server: <IconServer2 />
};

export function ProblemsPanel({ problems, services }: { problems: Problem[]; services: Service[] }) {
  return (
    <Panel>
      <PanelHead title="Needs attention">
        <LockdownButton />
      </PanelHead>
      {problems.length === 0 ? <EmptyRow>Nothing right now.</EmptyRow> : null}
      {problems.map((problem) => {
        const service = services.find((item) => item.id === problem.service || item.name === problem.service);
        return (
          <div key={problem.key} className={styles.item}>
            {service ? (
              <AppIcon hints={[service.name, service.target_url]} />
            ) : (
              <IconTile>{icons[problem.area] ?? <IconAlertTriangle />}</IconTile>
            )}
            <div>
              <strong>{problem.title}</strong>
              {problem.text ? <span>{problem.text}</span> : null}
            </div>
            {problem.href ? <LinkButton href={service ? `/services/detail?id=${service.id}` : problem.href}>Open</LinkButton> : null}
          </div>
        );
      })}
    </Panel>
  );
}
