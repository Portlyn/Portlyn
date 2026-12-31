"use client";

import { IconPlugConnectedX } from "@tabler/icons-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { formatDateTime, formatRelative } from "@/lib/format";
import type { Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";
import styles from "./services.module.css";

interface TerminalSession {
  id: number;
  user_email: string;
  login: string;
  remote_addr: string;
  started_at: string;
}

interface HostKey {
  fingerprint: string;
  confirmed_by: string;
  confirmed_at: string;
}

const columns: Column<TerminalSession>[] = [
  { key: "from", label: "From", width: "minmax(0, 1fr)", show: "tablet", render: (session) => session.remote_addr },
  {
    key: "started",
    label: "Started",
    width: "130px",
    render: (session) => <span title={formatDateTime(session.started_at)}>{formatRelative(session.started_at)}</span>
  }
];

export function TerminalPanel({ service }: { service: Service }) {
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<TerminalSession[]>(`/api/v1/terminal-sessions?service_id=${service.id}`),
        service.kind === "ssh" ? apiFetch<{ host_key: HostKey | null }>(`/api/v1/services/${service.id}/host-key`) : { host_key: null }
      ]),
    "The sessions could not be loaded.",
    10_000
  );
  const [ending, setEnding] = useState<number | null>(null);
  const forget = useLayer<true>();
  const { busy, run } = useAction();
  const [sessions, { host_key: hostKey }] = data ?? [null, { host_key: null }];

  const end = async (session: TerminalSession) => {
    setEnding(session.id);
    await run(() => apiFetch(`/api/v1/terminal-sessions/${session.id}`, { method: "DELETE" }), "The session could not be ended.");
    await reload();
    setEnding(null);
  };

  const confirmForget = async () => {
    if (await run(() => apiFetch(`/api/v1/services/${service.id}/host-key`, { method: "DELETE" }), "The key could not be forgotten.")) {
      forget.close();
      await reload();
    }
  };

  return (
    <Panel>
      <PanelHead title="Open sessions" />
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {sessions ? (
        <DataTable
          items={sessions}
          rowKey={(session) => session.id}
          main={(session) => ({ title: session.user_email, sub: session.login ? `as ${session.login}` : undefined })}
          columns={columns}
          actions={(session) => (
            <Button
              variant="quiet"
              iconOnly
              aria-label={`End the session of ${session.user_email}`}
              title="End session"
              busy={ending === session.id}
              onClick={() => void end(session)}
            >
              <IconPlugConnectedX />
            </Button>
          )}
          empty="Nobody is connected."
        />
      ) : error ? null : (
        <LoadingRows rows={1} />
      )}
      {hostKey ? (
        <div className={styles.hostKey}>
          <div>
            <span>Key of the machine</span>
            <span className="mono">{hostKey.fingerprint}</span>
            <span className="muted">
              Confirmed by {hostKey.confirmed_by}, {formatRelative(hostKey.confirmed_at)}
            </span>
          </div>
          <Button onClick={() => forget.show(true)}>Forget</Button>
        </div>
      ) : null}
      <ConfirmDialog
        open={forget.open}
        onClose={forget.close}
        onConfirm={() => void confirmForget()}
        title="Forget the key of this machine?"
        confirmLabel="Forget"
        busy={busy}
      >
        <p>Nobody can connect until an admin has confirmed the machine again.</p>
      </ConfirmDialog>
    </Panel>
  );
}
