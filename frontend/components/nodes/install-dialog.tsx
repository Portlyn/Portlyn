"use client";

import { useEffect, useState } from "react";

import { browserOrigin, findsContainers, hubAddress, type InstallMethod, installCommand, installMethods } from "@/components/nodes/machine-command";
import { installState, nodeRemedy, splitEndpoint } from "@/components/nodes/nodes";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Form, Segments, Switch } from "@/components/ui/field";
import { CopyLine } from "@/components/ui/notice";
import { Status } from "@/components/ui/status";
import { formatDateTime } from "@/lib/format";
import type { Node, NodeEnrollmentToken, NodeEnrollmentTokenCreateResponse, TunnelSettings } from "@/lib/types";

export function InstallDialog({
  open,
  created,
  tokens,
  nodes,
  tunnel,
  reload,
  onClose
}: {
  open: boolean;
  created: NodeEnrollmentTokenCreateResponse | null;
  tokens: NodeEnrollmentToken[];
  nodes: Node[];
  tunnel: TunnelSettings | null;
  reload: () => Promise<void>;
  onClose: () => void;
}) {
  const [method, setMethod] = useState<InstallMethod>("script");
  const token = tokens.find((item) => item.id === created?.id);
  const node = created ? nodes.find((item) => item.enrollment_token_id === created.id) : undefined;
  const state = installState(token, node);
  const waiting = open && state.tone !== "ok";
  const remedy = node && state.tone === "warn" ? nodeRemedy(node) : null;
  const { host, port } = splitEndpoint(tunnel?.server_endpoint, tunnel?.listen_port);

  useEffect(() => {
    if (!waiting) return;
    const timer = window.setInterval(() => void reload(), 2000);
    return () => window.clearInterval(timer);
  }, [reload, waiting]);

  const [containers, setContainers] = useState(false);
  return (
    <Dialog
      sticky
      open={open}
      onClose={onClose}
      title={created?.single_use ? `Install ${created.name}` : "Install nodes"}
      footer={
        <Button variant="primary" onClick={onClose}>
          Done
        </Button>
      }
    >
      {created ? (
        <Form>
          <div>
            <Segments label="System" value={method} onChange={setMethod} options={installMethods} />
          </div>
          {findsContainers(method) ? (
            <Switch
              label="Find Docker containers"
              hint={containers ? "The node gets full access to Docker" : undefined}
              checked={containers}
              onChange={setContainers}
            />
          ) : null}
          <CopyLine
            label="Copy command"
            value={installCommand(
              method,
              hubAddress(browserOrigin(), created.setup_command, tunnel?.server_endpoint),
              created.token,
              created.single_use ? created.name : undefined,
              containers && findsContainers(method)
            )}
          />
          {method === "compose" ? <p>Compose file for Synology, Unraid and TrueNAS.</p> : null}
          {method === "windows" ? <p>Run it in PowerShell as administrator.</p> : null}
          <p>
            Shown only now. Works {created.single_use ? "once" : "on several machines"} until {formatDateTime(created.expires_at)}.
            {host ? ` UDP port ${port} of ${host} has to be open.` : null}
          </p>
          <Status tone={state.tone}>{state.label}</Status>
          {remedy ? <p>{remedy}.</p> : null}
        </Form>
      ) : null}
    </Dialog>
  );
}
