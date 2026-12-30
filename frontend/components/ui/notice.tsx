"use client";

import { IconCheck, IconCopy } from "@tabler/icons-react";
import { type ReactNode, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { cx } from "@/lib/cx";
import styles from "./notice.module.css";

/** Only for something that is wrong or needs a decision, not for explanations. */
export function Notice({ tone = "bad", children, action }: { tone?: "bad" | "warn" | "plain"; children: ReactNode; action?: ReactNode }) {
  return (
    <div className={cx(styles.notice, tone !== "plain" && styles[tone])} role={tone === "bad" ? "alert" : undefined}>
      <div>{children}</div>
      {action}
    </div>
  );
}

export function LoadError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return <Notice action={<Button onClick={onRetry}>Try again</Button>}>{message}</Notice>;
}

export function CopyButton({ value, label = "Copy" }: { value: string; label?: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1600);
    return () => window.clearTimeout(timer);
  }, [copied]);
  return (
    <Button
      iconOnly
      aria-label={copied ? "Copied" : label}
      onClick={() => {
        void navigator.clipboard.writeText(value).then(() => setCopied(true));
      }}
    >
      {copied ? <IconCheck /> : <IconCopy />}
    </Button>
  );
}

/** A command, token or key with a copy button. */
export function CopyLine({ value, label }: { value: string; label?: string }) {
  return (
    <div className={styles.secret}>
      <code>{value}</code>
      <CopyButton value={value} label={label} />
    </div>
  );
}
