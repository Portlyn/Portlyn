import Link from "next/link";
import type { ReactNode } from "react";

import styles from "./crumbs.module.css";

/** The way back from a detail page to its list. */
export function Crumbs({ href, label, children }: { href: string; label: string; children: ReactNode }) {
  return (
    <nav className={styles.crumbs} aria-label="Breadcrumb">
      <Link href={href}>{label}</Link>
      <span aria-hidden>/</span>
      <strong>{children}</strong>
    </nav>
  );
}
