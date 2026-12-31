import type { ReactNode } from "react";

import { cx } from "@/lib/cx";
import styles from "./status.module.css";

export type Tone = "ok" | "bad" | "warn" | "wait" | "off";

export function Status({ tone, children, title }: { tone: Tone; children: ReactNode; title?: string }) {
  return (
    <span className={cx(styles.status, tone !== "off" && styles[tone])} title={title}>
      {children}
    </span>
  );
}
