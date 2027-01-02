"use client";

import { IconDeviceDesktop, IconTerminal2 } from "@tabler/icons-react";
import { type ReactNode, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { IconTile } from "@/components/ui/app-icon";
import { Notice } from "@/components/ui/notice";
import { useT } from "@/lib/language";
import { type TerminalInfo, endingOf } from "./connection";
import styles from "./terminal.module.css";

/** The keyboard of a phone covers the page without changing its height. */
function useVisibleHeight() {
  const [height, setHeight] = useState<number>();
  useEffect(() => {
    const viewport = window.visualViewport;
    if (!viewport) return;
    const update = () => setHeight(viewport.height);
    update();
    viewport.addEventListener("resize", update);
    return () => viewport.removeEventListener("resize", update);
  }, []);
  return height;
}

const icons = { ssh: IconTerminal2, vnc: IconDeviceDesktop };

export function ConnectFrame({ info, children }: { info: TerminalInfo; children: ReactNode }) {
  const Icon = icons[info.kind];
  return (
    <main className={styles.alone}>
      <div className={styles.column}>
        <header>
          <IconTile large>
            <Icon />
          </IconTile>
          <h1>{info.name}</h1>
        </header>
        {children}
      </div>
    </main>
  );
}

export function SessionFrame({
  info,
  buttons,
  notice,
  keys,
  children
}: {
  info: TerminalInfo;
  buttons: ReactNode;
  notice?: ReactNode;
  keys?: ReactNode;
  children: ReactNode;
}) {
  const height = useVisibleHeight();
  const Icon = icons[info.kind];
  return (
    <main className={styles.session} style={height ? { height } : undefined}>
      <header className={styles.bar}>
        <Icon size={18} aria-hidden />
        <h1>{info.name}</h1>
        <div>{buttons}</div>
      </header>
      {notice}
      <div className={styles.screen}>{children}</div>
      {keys}
    </main>
  );
}

export function EndNotice({ reason, name, onAgain }: { reason: string; name: string; onAgain?: () => void }) {
  const t = useT();
  const ending = endingOf(reason, name);
  return (
    <Notice
      tone={ending.calm ? "plain" : "bad"}
      action={
        ending.signIn ? (
          <Button onClick={() => window.location.reload()}>{t("signIn.button")}</Button>
        ) : onAgain ? (
          <Button onClick={onAgain}>{t("terminal.connectAgain")}</Button>
        ) : undefined
      }
    >
      {ending.text}
    </Notice>
  );
}

/** Closing the tab by mistake would end what runs in it. */
export function useLeaveWarning(open: boolean) {
  useEffect(() => {
    if (!open) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [open]);
}
