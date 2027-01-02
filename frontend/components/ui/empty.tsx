"use client";

import type { ReactNode } from "react";

import { useT } from "@/lib/language";
import styles from "./empty.module.css";

export function EmptyRow({ children }: { children: ReactNode }) {
  return <div className={styles.row}>{children}</div>;
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className={styles.empty}>
      <strong>{title}</strong>
      {children}
    </div>
  );
}

export function LoadingRows({ rows = 4 }: { rows?: number }) {
  const t = useT();
  return (
    <div className={styles.bones} role="status" aria-label={t("action.loading")}>
      {Array.from({ length: rows }, (_, index) => (
        <span key={index} />
      ))}
    </div>
  );
}

export function LoadingPage() {
  const t = useT();
  return (
    <div className={styles.center} role="status" aria-label={t("action.loading")}>
      <span className={styles.spinner} />
    </div>
  );
}
