"use client";

import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer } from "@/components/ui/dialog";
import { Form, Switch } from "@/components/ui/field";
import type { ContainerList, ContainerServer } from "@/lib/containers";

export interface LabelRequest {
  server: ContainerServer;
  allowed: boolean;
}

interface Shared {
  open: boolean;
  onClose: () => void;
  list: ContainerList;
  serverName: (nodeID: number | null) => string;
}

export function LabelDrawer({ open, onClose, list, serverName, onChange }: Shared & { onChange: (server: ContainerServer, allowed: boolean) => void }) {
  return (
    <Drawer open={open} onClose={onClose} title="Publish by label" footer={<Button onClick={onClose}>Done</Button>}>
      <Form>
        {list.servers.map((server) => (
          <Switch
            key={server.node_id ?? 0}
            label={serverName(server.node_id)}
            checked={server.labels_allowed}
            onChange={(allowed) => onChange(server, allowed)}
          />
        ))}
      </Form>
    </Drawer>
  );
}

export function LabelsConfirm({ request, open, busy, list, serverName, onClose, onConfirm }: Shared & { request: LabelRequest | null; busy: boolean; onConfirm: () => void }) {
  const place = request ? serverName(request.server.node_id) : "";
  const affected = list.services.filter((item) => item.by_label && item.node_id === request?.server.node_id);
  return (
    <ConfirmDialog
      open={open}
      onClose={onClose}
      onConfirm={onConfirm}
      busy={busy}
      title={request?.allowed ? `Allow labels on ${place}?` : `Turn off labels on ${place}?`}
      confirmLabel={request?.allowed ? "Allow" : "Turn off"}
    >
      {request?.allowed ? (
        <p>Whoever can start containers there can publish them.</p>
      ) : affected.length > 0 ? (
        <p>Paused by this: {affected.map((item) => item.container).join(", ")}.</p>
      ) : null}
    </ConfirmDialog>
  );
}
