"use client";

import { useState } from "react";

import styles from "@/components/logs/logs.module.css";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { CopyLine, Notice } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";
import { formatNumber } from "@/lib/format";
import { useAction } from "@/lib/use-action";

interface ChainResult {
  valid: boolean;
  verified?: number;
  latest_hash?: string;
  reason?: string;
}

/** Every entry carries a hash of the one before it, so later changes show up here. */
export function ChainCheck() {
  const [result, setResult] = useState<ChainResult | null>(null);
  const [open, setOpen] = useState(false);
  const { busy, run } = useAction();

  const check = async () => {
    const done = await run(
      async () => setResult(await apiFetch<ChainResult>("/api/v1/audit-logs/verify")),
      "The log could not be checked."
    );
    if (done) setOpen(true);
  };

  return (
    <>
      <Button busy={busy} onClick={() => void check()}>
        Check integrity
      </Button>
      <Dialog open={open} onClose={() => setOpen(false)} title={result?.valid ? "Log is intact" : "Log was changed"}>
        {result?.valid ? (
          <div className={styles.chain}>
            <p>{formatNumber(result.verified ?? 0)} entries checked. Hash of the last one:</p>
            <CopyLine value={result.latest_hash ?? ""} label="Copy hash" />
          </div>
        ) : (
          <Notice>{result?.reason}</Notice>
        )}
      </Dialog>
    </>
  );
}
