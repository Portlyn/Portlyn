"use client";

import { useState } from "react";

import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { CopyButton, Notice } from "@/components/ui/notice";
import { cx } from "@/lib/cx";
import { useT } from "@/lib/language";
import { useAction } from "@/lib/use-action";
import styles from "./game-servers.module.css";
import { joinServer, type MyServer, stateOf } from "./servers";

function Row({ server, joined, note }: { server: MyServer; joined: () => Promise<unknown>; note: (text: string | null) => void }) {
  const t = useT();
  const { busy, run } = useAction();
  const state = stateOf(server);
  const join = () => run(async () => note(await joinServer(server, joined)), t("join.failed"));
  return (
    <li>
      <AppIcon hints={[server.game, server.name]} />
      <strong>{server.name}</strong>
      <span className={styles.address}>{server.address}</span>
      {state ? <span className={cx(styles.state, state.tone && styles[state.tone])}>{state.label}</span> : null}
      <span className={styles.action}>
        {server.join ? (
          <Button variant="primary" busy={busy} aria-label={t("join.title", { name: server.name })} onClick={() => void join()}>
            {t("join.button")}
          </Button>
        ) : (
          <CopyButton value={server.address} label={`${t("join.copyAddress")}: ${server.name}`} />
        )}
      </span>
    </li>
  );
}

export function GameServers({ servers, reload }: { servers: MyServer[]; reload: () => Promise<unknown> }) {
  const t = useT();
  const [missing, setMissing] = useState<string | null>(null);
  return (
    <section>
      <h2>{t("home.gameServers")}</h2>
      {missing ? <Notice tone="warn">{missing}</Notice> : null}
      <ul className={styles.list}>
        {servers.map((server) => (
          <Row key={server.id} server={server} joined={reload} note={setMissing} />
        ))}
      </ul>
    </section>
  );
}
