"use client";

import { useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { Form, TextField } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { Status } from "@/components/ui/status";
import { formatDateTime } from "@/lib/format";
import { playersText } from "@/lib/games";
import type { JoinView as View } from "@/lib/join";
import type { AuthUISettings } from "@/lib/types";
import styles from "./join.module.css";

type Port = NonNullable<View["ports"]>[number];

function PortStatus({ port }: { port: Port }) {
  if (port.paused) return <Status tone="off">Paused by the owner</Status>;
  if (port.refused) return <Status tone="bad">Your address is not allowed here</Status>;
  if (!port.status) return null;
  if (!port.status.online) return <Status tone="bad">The server does not answer</Status>;
  return (
    <Status tone="ok">
      {port.status.max_players > 0 ? `${playersText(port.status)} playing` : "The server answers"}
      {port.status.version ? `, ${port.status.version}` : ""}
    </Status>
  );
}

function addressNote(view: View) {
  if (!view.ipv4 && !view.ipv6) {
    return "The server cannot see your address. Ask the owner to let you in.";
  }
  return view.missing_ipv4 ? "Only your IPv6 address is known. If the game does not connect, turn IPv6 off and open this page again." : null;
}

export function JoinView({
  ui,
  view,
  error,
  busy,
  checking,
  join,
  retry
}: {
  ui: AuthUISettings;
  view: View | null;
  error: string | null;
  busy: boolean;
  checking: boolean;
  join: (name: string) => Promise<void>;
  retry: () => void;
}) {
  const [name, setName] = useState("");
  const [checked, setChecked] = useState(false);
  const missing = name.trim() ? null : "Your name";

  if (!view) {
    return (
      <AuthFrame ui={ui} title="Joining did not work">
        <Notice>{error}</Notice>
        <Button wide onClick={retry}>
          Try again
        </Button>
      </AuthFrame>
    );
  }

  const until = view.expires_at ? `Open until ${formatDateTime(view.expires_at)}` : null;
  const look = { ui, icon: <AppIcon hints={[view.ports?.[0]?.game, view.name]} large />, branded: true };

  if (!view.joined) {
    return (
      <AuthFrame {...look} title={`Join ${view.name}`} note={until}>
        <Form
          onSubmit={() => {
            if (missing) {
              setChecked(true);
              return;
            }
            void join(name.trim());
          }}
        >
          <TextField
            label="Your name"
            name="nickname"
            autoComplete="nickname"
            maxLength={40}
            value={name}
            onChange={setName}
            error={checked && missing}
            large
            autoFocus
          />
          {error ? <Notice>{error}</Notice> : null}
          <Button type="submit" variant="primary" wide busy={busy}>
            Join
          </Button>
        </Form>
      </AuthFrame>
    );
  }

  const note = checking ? null : addressNote(view);
  const ports = view.ports ?? [];
  return (
    <AuthFrame {...look} title={view.name} note={until}>
      {error ? <Notice>{error}</Notice> : null}
      {ports.map((port) => (
        <section key={`${port.name} ${port.address}`} className={styles.port} aria-label={port.name}>
          <div className={styles.label}>{ports.length > 1 ? port.name : "Type this into the game"}</div>
          <CopyLine value={port.address} label="Copy address" />
          <PortStatus port={port} />
        </section>
      ))}
      {note ? <Notice tone="warn">{note}</Notice> : null}
    </AuthFrame>
  );
}
