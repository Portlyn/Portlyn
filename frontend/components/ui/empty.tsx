import type { ReactNode } from "react";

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
  return (
    <div className={styles.bones} role="status" aria-label="Loading">
      {Array.from({ length: rows }, (_, index) => (
        <span key={index} />
      ))}
    </div>
  );
}

export function LoadingPage() {
  return (
    <div className={styles.center} role="status" aria-label="Loading">
      <span className={styles.spinner} />
    </div>
  );
}
