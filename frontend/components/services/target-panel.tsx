"use client";

import { Button } from "@/components/ui/button";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatRelative } from "@/lib/format";
import type { Node, Service } from "@/lib/types";
import { answerProblem, serviceState } from "./service-state";

export function TargetPanel({ service, node, onEdit }: { service: Service; node?: Node; onEdit: () => void }) {
  const state = serviceState(service);
  return (
    <Panel>
      <PanelHead title="Target">
        <Button onClick={onEdit}>Edit</Button>
      </PanelHead>
      <Facts
        narrow
        items={[
          [
            "Status",
            <Status key="status" tone={state.tone}>
              {state.label}
            </Status>
          ],
          state.tone === "bad" && ["Problem", answerProblem(service.service_status_error)],
          ["Runs on", service.node_id ? (node?.name ?? "Unknown node") : "This server"],
          [
            "Address",
            <span key="address" className="mono">
              {service.target_url.replace(/^http:\/\//, "")}
            </span>
          ],
          service.pass_host_header && ["Host name", "Passed on"],
          service.upstream_skip_verify && ["Certificate", "Not checked"],
          ["Checked", formatRelative(service.service_status_checked_at)]
        ]}
      />
    </Panel>
  );
}
