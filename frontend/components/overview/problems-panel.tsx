import { IconAlertTriangle, IconCertificate, IconServer2, IconSettings, IconSitemap } from "@tabler/icons-react";
import { type ReactElement, useState } from "react";

import { LockdownButton } from "@/components/lockdown/lockdown-button";
import { AccessRequests } from "@/components/overview/access-requests";
import type { Problem } from "@/components/system/problems";
import { AppIcon, IconTile } from "@/components/ui/app-icon";
import { Button, LinkButton } from "@/components/ui/button";
import { EmptyRow } from "@/components/ui/empty";
import { Panel, PanelFoot, PanelHead } from "@/components/ui/panel";
import type { AccessRequest } from "@/lib/people";
import type { Service } from "@/lib/types";
import styles from "./overview.module.css";

const icons: Record<string, ReactElement> = {
  Certificate: <IconCertificate />,
  Node: <IconSitemap />,
  Settings: <IconSettings />,
  Server: <IconServer2 />
};

const SHORT = 6;

export function ProblemsPanel({
  problems,
  services,
  requests,
  onAnswered
}: {
  problems: Problem[];
  services: Service[];
  requests: AccessRequest[];
  onAnswered: () => Promise<void>;
}) {
  const [all, setAll] = useState(false);
  return (
    <Panel>
      <PanelHead title="Needs attention">
        <LockdownButton />
      </PanelHead>
      <AccessRequests requests={requests} services={services} onAnswered={onAnswered} />
      {problems.length === 0 && requests.length === 0 ? <EmptyRow>Nothing right now.</EmptyRow> : null}
      {(all ? problems : problems.slice(0, SHORT)).map((problem) => {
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
      {problems.length > SHORT ? (
        <PanelFoot>
          <span>{all ? "" : `${problems.length - SHORT} more`}</span>
          <Button onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>
        </PanelFoot>
      ) : null}
    </Panel>
  );
}
