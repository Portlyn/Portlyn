"use client";

import dynamic from "next/dynamic";
import { useCallback, useEffect, useState } from "react";

import { type TerminalInfo, readTerminalInfo } from "@/components/terminal/connection";
import styles from "@/components/terminal/terminal.module.css";
import { LoadingPage } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { languageReady, useT } from "@/lib/language";

const views = {
  ssh: dynamic(() => import("@/components/terminal/ssh-view"), { ssr: false, loading: LoadingPage }),
  vnc: dynamic(() => import("@/components/terminal/vnc-view"), { ssr: false, loading: LoadingPage })
};

export default function TerminalPage() {
  const t = useT();
  const [info, setInfo] = useState<TerminalInfo | null>(null);
  const [failed, setFailed] = useState(false);
  const load = useCallback(() => {
    setFailed(false);
    void Promise.allSettled([readTerminalInfo(), languageReady()]).then(([found]) => {
      if (found.status === "rejected") {
        setFailed(true);
        return;
      }
      document.title = found.value.name;
      setInfo(found.value);
    });
  }, []);
  useEffect(load, [load]);

  if (failed) {
    return (
      <main className={styles.alone}>
        <LoadError message={t("service.pageFailed")} onRetry={load} />
      </main>
    );
  }
  if (!info) return <LoadingPage />;
  const View = views[info.kind];
  return <View info={info} />;
}
