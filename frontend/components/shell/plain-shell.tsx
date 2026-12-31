import Link from "next/link";
import type { ReactNode } from "react";

import styles from "./plain-shell.module.css";

/** The frame for people who only open apps. */
export function PlainShell({ children, account }: { children: ReactNode; account: ReactNode }) {
  return (
    <div className={styles.shell}>
      <header>
        <Link href="/apps" className={styles.brand}>
          <img src="/logo.svg" alt="" />
          <span>Portlyn</span>
        </Link>
        {account}
      </header>
      <main>{children}</main>
    </div>
  );
}
