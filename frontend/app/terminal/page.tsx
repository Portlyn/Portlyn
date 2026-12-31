"use client";

import dynamic from "next/dynamic";
import { useCallback, useEffect, useState } from "react";

import { type TerminalInfo, readTerminalInfo } from "@/components/terminal/connection";
import styles from "@/components/terminal/terminal.module.css";
import { LoadingPage } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";

const views = {
  ssh: dynamic(() => import("@/components/terminal/ssh-view"), { ssr: false, loading: LoadingPage }),
  vnc: dynamic(() => import("@/components/terminal/vnc-view"), { ssr: false, loading: LoadingPage })
};

export default function TerminalPage() {
  const [info, setInfo] = useState<TerminalInfo | null>(null);
  const [failed, setFailed] = useState(false);
  const load = useCallback(() => {
    setFailed(false);
    readTerminalInfo().then(
      (found) => {
        document.title = found.name;
        setInfo(found);
      },
      () => setFailed(true)
    );
  }, []);
  useEffect(load, [load]);

  if (failed) {
    return (
      <main className={styles.alone}>
        <LoadError message="This page could not be opened." onRetry={load} />
      </main>
    );
  }
  if (!info) return <LoadingPage />;
  const View = views[info.kind];
  return <View info={info} />;
}
