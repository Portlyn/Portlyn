"use client";

import { useState } from "react";

import { hubUrl, type InstallMethod, installCommand } from "@/components/nodes/install-command";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Form, Segments } from "@/components/ui/field";
import { CopyLine } from "@/components/ui/notice";
import { Status } from "@/components/ui/status";
import { formatDateTime } from "@/lib/format";
import type { Node, NodeEnrollmentTokenCreateResponse } from "@/lib/types";

const methods: Array<{ value: InstallMethod; label: string }> = [
  { value: "script", label: "Linux, macOS" },
  { value: "docker", label: "Docker" },
  { value: "windows", label: "Windows" }
];

export function InstallDialog({
  open,
  token,
  connected,
  onClose
}: {
  open: boolean;
  token: NodeEnrollmentTokenCreateResponse | null;
  connected?: Node;
  onClose: () => void;
}) {
  const [method, setMethod] = useState<InstallMethod>("script");
  return (
    <Dialog
      sticky
      open={open}
      onClose={onClose}
      title={token?.single_use ? `Install ${token.name}` : "Install nodes"}
      footer={
        <Button variant="primary" onClick={onClose}>
          Done
        </Button>
      }
    >
      {token ? (
        <Form>
          <div>
            <Segments label="System" value={method} onChange={setMethod} options={methods} />
          </div>
          <CopyLine
            label="Copy command"
            value={installCommand(method, hubUrl(), token.token, token.single_use ? token.name : undefined)}
          />
          <p>
            Shown only now. Works {token.single_use ? "once" : "on several machines"} until {formatDateTime(token.expires_at)}.
          </p>
          {connected ? (
            <Status tone="ok">{connected.name} is connected</Status>
          ) : (
            <Status tone="wait">Waiting for the node</Status>
          )}
        </Form>
      ) : null}
    </Dialog>
  );
}
