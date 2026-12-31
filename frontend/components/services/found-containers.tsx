"use client";

import { IconEye, IconEyeOff, IconTag } from "@tabler/icons-react";
import { useState } from "react";

import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { RowMenu } from "@/components/ui/menu";
import { Notice } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { appName, type Container, type ContainerServer, containerKey, iconHints, pagePort, unpublished, waitingForLabels } from "@/lib/containers";
import { useLayer } from "@/lib/use-layer";
import { LabelDrawer, type LabelRequest, LabelsConfirm } from "./container-labels";
import type { useContainers } from "./use-containers";

/** What runs on the servers and has no service yet, with everything that needs a decision above it. */
export function FoundContainers({
  containers,
  serverName,
  onPublish
}: {
  containers: ReturnType<typeof useContainers>;
  serverName: (nodeID: number | null) => string;
  onPublish: (container: Container) => void;
}) {
  const { list, busy, hide, allowLabels } = containers;
  const [showHidden, setShowHidden] = useState(false);
  const labels = useLayer<true>();
  const onServer = (nodeID: number | null) => (nodeID === null ? "this server" : serverName(nodeID));
  const confirm = useLayer<LabelRequest>();

  if (list.servers.length === 0) return null;

  const hiddenOnes = unpublished(list, true);
  const hidden = showHidden && hiddenOnes.length > 0;
  const shown = hidden ? hiddenOnes : unpublished(list);
  const ask = (server: ContainerServer, allowed: boolean) => confirm.show({ server, allowed });
  const apply = async () => {
    if (confirm.item && (await allowLabels(confirm.item.server, confirm.item.allowed))) confirm.close();
  };

  const columns: Column<Container>[] = [
    { key: "place", label: "Runs on", width: "minmax(0, 1fr)", show: "tablet", render: (item) => serverName(item.node_id) },
    {
      key: "address",
      label: "Address",
      width: "minmax(0, 1fr)",
      show: "desktop",
      render: (item) => {
        const port = pagePort(item);
        return (
          <span className="mono">
            {port?.host}:{port?.port}
          </span>
        );
      }
    },
    {
      key: "publish",
      label: "",
      width: "84px",
      render: (item) => (
        <Button aria-label={`Publish ${appName(item)}`} onClick={() => onPublish(item)}>
          Publish
        </Button>
      )
    }
  ];

  return (
    <>
      {list.servers.map((server) =>
        server.error ? (
          <Notice key={`error-${server.node_id}`} tone="warn">
            Containers on {onServer(server.node_id)} cannot be read: {server.error}.
          </Notice>
        ) : null
      )}
      {waitingForLabels(list).map(({ server, containers: waiting }) => (
        <Notice key={`labels-${server.node_id}`} tone="plain" action={<Button onClick={() => ask(server, true)}>Allow</Button>}>
          Containers on {onServer(server.node_id)} want to be published by label: {waiting.map((item) => item.name).join(", ")}.
        </Notice>
      ))}
      {list.containers.map((item) =>
        item.problem && !item.hidden ? (
          <Notice key={`problem-${containerKey(item)}`} tone="warn">
            Container {item.name} on {onServer(item.node_id)}: {item.problem}.
          </Notice>
        ) : null
      )}
      <Panel>
        <PanelHead title={hidden ? "Hidden containers" : "Found on your servers"}>
          <RowMenu
            label="More for containers"
            entries={[
              { label: "Labels", icon: <IconTag />, onSelect: () => labels.show(true) },
              hidden
                ? { label: "Back to found containers", icon: <IconEye />, onSelect: () => setShowHidden(false) }
                : {
                    label: "Hidden containers",
                    icon: <IconEyeOff />,
                    disabled: hiddenOnes.length === 0,
                    onSelect: () => setShowHidden(true)
                  }
            ]}
          />
        </PanelHead>
        <DataTable
          items={shown}
          rowKey={containerKey}
          main={(item) => ({ title: appName(item), sub: `${item.name}, ${item.image}`, icon: <AppIcon hints={iconHints(item)} /> })}
          columns={columns}
          actions={(item) => (
            <RowMenu
              label={`Actions for ${item.name}`}
              entries={[
                item.labels?.hide === "true"
                  ? { label: "Hidden by label", icon: <IconTag />, disabled: true }
                  : item.hidden
                    ? { label: "Show again", icon: <IconEye />, onSelect: () => void hide(item, false) }
                    : { label: "Hide", icon: <IconEyeOff />, onSelect: () => void hide(item, true) }
              ]}
            />
          )}
          empty="Nothing new."
        />
      </Panel>
      <LabelDrawer open={labels.open} onClose={labels.close} list={list} serverName={serverName} onChange={ask} />
      <LabelsConfirm request={confirm.item} open={confirm.open} busy={busy} list={list} serverName={onServer} onClose={confirm.close} onConfirm={() => void apply()} />
    </>
  );
}
