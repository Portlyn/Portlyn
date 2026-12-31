"use client";

import { Button } from "@/components/ui/button";
import { type Fact, Facts, Panel, PanelHead } from "@/components/ui/panel";
import { deliveryOf, type HeaderRule } from "@/lib/service-delivery";
import type { Service } from "@/lib/types";
import styles from "./services.module.css";

function Headers({ rules }: { rules: HeaderRule[] }) {
  return (
    <span className={styles.lines}>
      {rules.map((rule) => (
        <span key={rule.name}>{rule.remove ? `${rule.name} taken out` : `${rule.name}: ${rule.hidden ? "hidden" : rule.value}`}</span>
      ))}
    </span>
  );
}

export function MorePanel({ service, onEdit }: { service: Service; onEdit: () => void }) {
  const settings = deliveryOf(service);
  const items: Fact[] = [
    settings.maintenance.when_down && ["While down", "Maintenance page"],
    settings.answer_seconds > 0 && ["Wait for an answer", `${settings.answer_seconds} seconds`],
    settings.upload_mb > 0 && ["Largest upload", `${settings.upload_mb} MB`],
    settings.compress && ["Text", "Compressed"],
    settings.security_headers && ["Security headers", "On"],
    settings.request_headers.length > 0 && ["Headers for the app", <Headers key="app" rules={settings.request_headers} />],
    settings.response_headers.length > 0 && ["Headers for the browser", <Headers key="browser" rules={settings.response_headers} />],
    settings.keep_path && ["Path", `${service.path} is kept`],
    settings.http2 && ["Protocol", "HTTP/2"],
    Boolean(service.upstream_server_name) && ["TLS host name", service.upstream_server_name]
  ];
  return (
    <Panel>
      <PanelHead title="Options" note={items.some(Boolean) ? undefined : "defaults"}>
        <Button onClick={onEdit}>Edit</Button>
      </PanelHead>
      <Facts narrow items={items} />
    </Panel>
  );
}
