"use client";

import { IconArrowDown, IconArrowUp, IconHeartbeat, IconPencil, IconPlus, IconPower, IconTrash } from "@tabler/icons-react";

import { Button } from "@/components/ui/button";
import { type MenuEntry, RowMenu } from "@/components/ui/menu";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatRelative } from "@/lib/format";
import type { Node, Service, ServiceTarget } from "@/lib/types";
import { answerProblem, isTerminal, isWaking, serviceState } from "./service-state";
import styles from "./target-panel.module.css";
import { addressOf, listPayload, moved, targetState, targetsOf } from "./targets";

export function TargetPanel({
  service,
  nodes,
  locked,
  onEdit,
  onCheck,
  onSave,
  onWake
}: {
  service: Service;
  nodes: Node[];
  /** The labels of a container decide where the first target is. */
  locked: boolean;
  /** Without a target a new one is added. */
  onEdit: (target: ServiceTarget | null) => void;
  onCheck: () => void;
  onSave: (payload: Record<string, unknown>) => void;
  onWake: (target: ServiceTarget) => void;
}) {
  const targets = targetsOf(service);
  const place = (target: ServiceTarget) => (target.node_id ? (nodes.find((node) => node.id === target.node_id)?.name ?? "Unknown node") : "This server");
  const canWake = (target: ServiceTarget) => target.mac !== "" && target.status !== "healthy" && !isWaking(target);
  const add: MenuEntry = targets.length < 10 && { label: "Add target", icon: <IconPlus />, onSelect: () => onEdit(null) };
  const terminal = isTerminal(service.kind);
  const check: MenuEntry = !terminal && { label: "Health check", icon: <IconHeartbeat />, onSelect: onCheck };

  if (targets.length === 1) {
    const [target] = targets;
    const state = serviceState(service);
    return (
      <Panel>
        <PanelHead title="Target">
          {canWake(target) ? <Button onClick={() => onWake(target)}>Wake</Button> : null}
          <Button onClick={() => onEdit(target)}>Edit</Button>
          <RowMenu label="More for the target" entries={[add, check]} />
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
            ["Runs on", place(target)],
            [
              "Address",
              <span key="address" className="mono">
                {addressOf(target)}
              </span>
            ],
            !terminal && service.pass_host_header && ["Host name", "Passed on"],
            service.upstream_skip_verify && ["Certificate", "Not checked"],
            service.kind !== "vnc" && ["Checked", formatRelative(service.service_status_checked_at)]
          ]}
        />
      </Panel>
    );
  }

  return (
    <Panel>
      <PanelHead title="Targets" note={service.spread_targets ? "all in use" : "in this order"}>
        <RowMenu
          label="More for all targets"
          entries={[
            add,
            check,
            !terminal && {
              label: service.spread_targets ? "Use the first that answers" : "Use all at once",
              onSelect: () => onSave({ spread_targets: !service.spread_targets })
            }
          ]}
        />
      </PanelHead>
      <ol className={styles.list}>
        {targets.map((target, index) => {
          const state = targetState(service, target);
          return (
            <li key={target.id}>
              <div>
                <span className="mono">{addressOf(target)}</span>
                <small>{place(target)}</small>
                <Status tone={state.tone}>{state.label}</Status>
                {state.tone === "bad" ? <small>{answerProblem(target.error)}</small> : null}
              </div>
              {canWake(target) ? <Button onClick={() => onWake(target)}>Wake</Button> : null}
              <RowMenu
                label={`Actions for ${addressOf(target)}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => onEdit(target) },
                  index > (locked ? 1 : 0) && { label: "Move up", icon: <IconArrowUp />, onSelect: () => onSave(listPayload(moved(targets, index, index - 1))) },
                  !(locked && index === 0) && index < targets.length - 1 && {
                    label: "Move down",
                    icon: <IconArrowDown />,
                    onSelect: () => onSave(listPayload(moved(targets, index, index + 1)))
                  },
                  target.mac !== "" && { label: "Wake", icon: <IconPower />, onSelect: () => onWake(target) },
                  !(locked && index === 0) && "line",
                  !(locked && index === 0) && {
                    label: "Remove",
                    icon: <IconTrash />,
                    danger: true,
                    onSelect: () => onSave(listPayload(targets.filter((item) => item !== target)))
                  }
                ]}
              />
            </li>
          );
        })}
      </ol>
    </Panel>
  );
}
