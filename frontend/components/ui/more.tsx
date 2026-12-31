import { IconChevronRight } from "@tabler/icons-react";
import type { ReactNode } from "react";

import styles from "./more.module.css";

/** Keeps what only few people need out of sight. */
export function More({ label = "More", open, children }: { label?: string; open?: boolean; children: ReactNode }) {
  return (
    <details className={styles.more} open={open}>
      <summary>
        <IconChevronRight />
        {label}
      </summary>
      <div>{children}</div>
    </details>
  );
}
