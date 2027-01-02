"use client";

import { IconUser } from "@tabler/icons-react";

import { formatClock } from "@/components/logs/format";
import { nodeState, nodeUse } from "@/components/nodes/nodes";
import { FirstSteps } from "@/components/overview/first-steps";
import styles from "@/components/overview/overview.module.css";
import { ProblemsPanel } from "@/components/overview/problems-panel";
import { refusalsOf } from "@/components/overview/refused";
import { problemsOf } from "@/components/system/problems";
import { TrafficPanel } from "@/components/traffic/traffic-panel";
import { AppIcon, IconTile } from "@/components/ui/app-icon";
import { LinkButton } from "@/components/ui/button";
import { EmptyRow, LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { Columns, PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { apiFetch } from "@/lib/api";
import type { AccessRequest } from "@/lib/people";
import type { AuditLogListResponse, Node, PortForward, Service, SystemOverview } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

const HOUR = 3_600_000;
const REFUSED_SHOWN = 6;

function loadOverview() {
  const since = Math.floor((Date.now() - 24 * HOUR) / 1000);
  return Promise.all([
    apiFetch<SystemOverview>("/api/v1/system/overview"),
    apiFetch<Service[]>("/api/v1/services"),
    apiFetch<Node[]>("/api/v1/nodes"),
    apiFetch<PortForward[]>("/api/v1/port-forwards"),
    apiFetch<AuditLogListResponse>(`/api/v1/audit-logs?action_like=proxy_access&from=${since}&limit=200`),
    apiFetch<AuditLogListResponse>(`/api/v1/audit-logs?action_like=%25failed&from=${since}&limit=200`),
    apiFetch<AccessRequest[]>("/api/v1/access-requests")
  ]);
}

export default function OverviewPage() {
  const { data, error, reload } = useResource(loadOverview, "The overview could not be loaded.", 15_000);
  if (!data) {
    return error ? (
      <LoadError message={error} onRetry={reload} />
    ) : (
      <Panel>
        <LoadingRows rows={6} />
      </Panel>
    );
  }

  const [overview, services, nodes, ports, denied, failed, asked] = data;
  const refusals = refusalsOf([...denied.items, ...failed.items], services).slice(0, REFUSED_SHOWN);
  const problems = problemsOf(overview);
  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {services.length === 0 ? <FirstSteps domains={overview.counts.domains} /> : null}
      {services.length > 0 || problems.length > 0 ? <ProblemsPanel problems={problems} services={services} requests={asked} onAnswered={reload} /> : null}
      {services.length === 0 && ports.length === 0 ? null : (
        <Columns
          aside={
            nodes.length > 0 ? (
              <Panel>
                <PanelHead title="Nodes">
                  <LinkButton href="/nodes">All</LinkButton>
                </PanelHead>
                {nodes.map((node) => {
                  const state = nodeState(node);
                  return (
                    <div key={node.id} className={styles.item}>
                      <div>
                        <strong>{node.name}</strong>
                        <span>{nodeUse(node, services, ports).label}</span>
                      </div>
                      <Status tone={state.tone}>{state.label}</Status>
                    </div>
                  );
                })}
              </Panel>
            ) : null
          }
        >
          <TrafficPanel action={<LinkButton href="/traffic">Details</LinkButton>} />
          <Panel>
            <PanelHead title="Refused" note="last 24 hours">
              <LinkButton href="/audit-logs">Audit log</LinkButton>
            </PanelHead>
            {refusals.length === 0 ? <EmptyRow>Nobody was turned away.</EmptyRow> : null}
            {refusals.map((item) => (
              <div key={item.key} className={styles.item}>
                {item.service ? (
                  <AppIcon hints={[item.service.name, item.service.target_url]} />
                ) : (
                  <IconTile>
                    <IconUser />
                  </IconTile>
                )}
                <div>
                  <strong>{item.title}</strong>
                  <span>
                    {item.text}
                    {item.count > 1 ? `, ${item.count} times` : ""}
                  </span>
                </div>
                <time dateTime={item.time}>{formatClock(item.time).slice(0, 5)}</time>
              </div>
            ))}
          </Panel>
        </Columns>
      )}
    </PageStack>
  );
}
