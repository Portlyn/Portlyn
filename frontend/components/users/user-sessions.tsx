"use client";

import { IconLogout } from "@tabler/icons-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Panel, PanelFoot, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { describeAgent, sessionState } from "@/components/users/users";
import { apiFetch } from "@/lib/api";
import { formatDateTime, formatRelative } from "@/lib/format";
import type { SessionInfo } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const SHORT = 6;

const stateLabels = { active: "Signed in", revoked: "Signed out", expired: "Expired" };

const columns: Column<SessionInfo>[] = [
  {
    key: "seen",
    label: "Last active",
    width: "minmax(0, 1fr)",
    render: (session) => {
      const value = session.last_seen_at ?? session.created_at;
      return <span title={formatDateTime(value)}>{formatRelative(value)}</span>;
    }
  },
  {
    key: "expires",
    label: "Expires",
    width: "minmax(0, 1fr)",
    show: "tablet",
    render: (session) => <span className="muted">{formatDateTime(session.expires_at)}</span>
  }
];

const stateColumn: Column<SessionInfo> = {
  key: "state",
  label: "Status",
  width: "110px",
  show: "tablet",
  render: (session) => <span className="muted">{stateLabels[sessionState(session)]}</span>
};

export function UserSessions({
  userID,
  own,
  sessions,
  reload
}: {
  userID: number;
  own: boolean;
  sessions: SessionInfo[];
  reload: () => Promise<void>;
}) {
  const [all, setAll] = useState(false);
  const [confirm, setConfirm] = useState<{ open: boolean; session?: SessionInfo }>({ open: false });
  const { busy, run } = useAction();

  const seen = (session: SessionInfo) => new Date(session.last_seen_at ?? session.created_at).getTime();
  const sorted = [...sessions].sort((a, b) => seen(b) - seen(a));
  const active = sorted.filter((session) => sessionState(session) === "active");
  const visible = all ? sorted : active.slice(0, SHORT);
  const more = active.length - Math.min(active.length, SHORT);
  const ended = sorted.length - active.length;
  const hidden = [more > 0 && `${more} more`, ended > 0 && `${ended} ended`].filter(Boolean).join(", ");

  const revoke = async () => {
    const path = `/api/v1/users/${userID}/sessions`;
    const done = await run(
      () =>
        confirm.session
          ? apiFetch(`${path}/${confirm.session.id}`, { method: "DELETE" })
          : apiFetch(`${path}/revoke-all`, { method: "POST" }),
      "The user could not be signed out."
    );
    if (done) {
      setConfirm({ ...confirm, open: false });
      await reload();
    }
  };

  return (
    <Panel>
      <PanelHead title="Sessions" note={active.length > 0 ? `${active.length} active` : undefined}>
        {active.length > 0 ? <Button onClick={() => setConfirm({ open: true })}>Sign out everywhere</Button> : null}
      </PanelHead>
      <DataTable
        items={visible}
        rowKey={(session) => session.id}
        mainLabel="Browser"
        mainWidth="minmax(0, 1.4fr)"
        main={(session) => ({ title: describeAgent(session.user_agent), sub: session.remote_addr })}
        columns={all ? [...columns, stateColumn] : columns}
        actions={(session) =>
          sessionState(session) === "active" ? (
            <Button
              variant="quiet"
              iconOnly
              aria-label={`Sign out ${describeAgent(session.user_agent)}, ${session.remote_addr}`}
              onClick={() => setConfirm({ open: true, session })}
            >
              <IconLogout />
            </Button>
          ) : null
        }
        empty="Not signed in anywhere."
      />
      {hidden ? (
        <PanelFoot>
          <span>{all ? `${sorted.length} sessions` : hidden}</span>
          <Button onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>
        </PanelFoot>
      ) : null}
      <ConfirmDialog
        open={confirm.open}
        onClose={() => setConfirm({ ...confirm, open: false })}
        onConfirm={() => void revoke()}
        title={confirm.session ? "End this session?" : "Sign out everywhere?"}
        confirmLabel="Sign out"
        busy={busy}
      >
        <p>
          {confirm.session
            ? `${describeAgent(confirm.session.user_agent)}, ${confirm.session.remote_addr}`
            : own
              ? "All sessions of your account end, this one too."
              : "All sessions of this user end."}
        </p>
      </ConfirmDialog>
    </Panel>
  );
}
