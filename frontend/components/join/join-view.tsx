"use client";

import { useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { Form, TextField } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { Status } from "@/components/ui/status";
import type { JoinView as View } from "@/lib/join";
import { t, useSpeech, useT } from "@/lib/language";
import type { AuthUISettings } from "@/lib/types";
import styles from "./join.module.css";

type Port = NonNullable<View["ports"]>[number];

function PortStatus({ port }: { port: Port }) {
  const t = useT();
  if (port.paused) return <Status tone="off">{t("join.paused")}</Status>;
  if (port.refused) return <Status tone="bad">{t("join.refused")}</Status>;
  if (!port.status) return null;
  if (!port.status.online) return <Status tone="bad">{t("join.noAnswer")}</Status>;
  return (
    <Status tone="ok">
      {port.status.max_players > 0 ? t("join.playing", { players: port.status.players, max: port.status.max_players }) : t("join.online")}
      {port.status.version ? `, ${port.status.version}` : ""}
    </Status>
  );
}

function addressNote(view: View) {
  if (!view.ipv4 && !view.ipv6) {
    return t("join.unseen");
  }
  return view.missing_ipv4 ? t("join.onlyIPv6") : null;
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
  const { t, date } = useSpeech();
  const [name, setName] = useState("");
  const [checked, setChecked] = useState(false);
  const missing = name.trim() ? null : t("invite.yourName");

  if (!view) {
    return (
      <AuthFrame ui={ui} title={t("join.failed")}>
        <Notice>{error}</Notice>
        <Button wide onClick={retry}>
          {t("action.retry")}
        </Button>
      </AuthFrame>
    );
  }

  const until = view.expires_at ? t("join.until", { date: date(view.expires_at, "") }) : null;
  const look = { ui, icon: <AppIcon hints={[view.ports?.[0]?.game, view.name]} large />, branded: true };

  if (!view.joined) {
    return (
      <AuthFrame {...look} title={t("join.title", { name: view.name })} note={until}>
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
            label={t("invite.yourName")}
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
            {t("join.button")}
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
          <div className={styles.label}>{ports.length > 1 ? port.name : t("join.typeThis")}</div>
          <CopyLine value={port.address} label={t("join.copyAddress")} />
          <PortStatus port={port} />
        </section>
      ))}
      {note ? <Notice tone="warn">{note}</Notice> : null}
    </AuthFrame>
  );
}
