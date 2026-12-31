"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Notice } from "@/components/ui/notice";
import { formatDateTime } from "@/lib/format";
import { useAction } from "@/lib/use-action";
import styles from "./lockdown.module.css";
import { setLockdown, useLockdown, useLockdownRefresh } from "./use-lockdown";

/** Stays on every page while a lockdown is on. */
export function LockdownBanner() {
  useLockdownRefresh();
  const lockdown = useLockdown();
  const [ending, setEnding] = useState(false);
  const { busy, run } = useAction();
  if (!lockdown?.active) return null;

  const end = async () => {
    if (await run(() => setLockdown(false), "The lockdown could not be ended.")) setEnding(false);
  };
  return (
    <div className={styles.banner}>
      <Notice action={<Button onClick={() => setEnding(true)}>End lockdown</Button>}>
        <strong>Lockdown, only people with an account get in</strong>
        <br />
        Started {formatDateTime(lockdown.changed_at)} by {lockdown.changed_by}
      </Notice>
      <ConfirmDialog open={ending} onClose={() => setEnding(false)} onConfirm={() => void end()} title="End the lockdown?" confirmLabel="End lockdown" busy={busy}>
        <p>Everything that was public before opens again.</p>
      </ConfirmDialog>
    </div>
  );
}
