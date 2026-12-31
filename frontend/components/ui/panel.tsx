import type { ReactNode } from "react";

import { cx } from "@/lib/cx";
import styles from "./panel.module.css";

export function Panel({ children, className, label }: { children: ReactNode; className?: string; label?: string }) {
  return (
    <section className={cx(styles.panel, className)} aria-label={label}>
      {children}
    </section>
  );
}

export function PanelHead({ title, note, children }: { title: ReactNode; note?: ReactNode; children?: ReactNode }) {
  return (
    <div className={styles.head}>
      <h2>
        {title}
        {note ? <small>{note}</small> : null}
      </h2>
      {children}
    </div>
  );
}

/** Search and filter, on phones in a line of their own. */
export function PanelFilters({ children }: { children: ReactNode }) {
  return <div className={styles.filters}>{children}</div>;
}

/** Buttons that stay together when the title leaves no room. */
export function PanelActions({ children }: { children: ReactNode }) {
  return <div className={styles.actions}>{children}</div>;
}

export function PanelBody({ children }: { children: ReactNode }) {
  return <div className={styles.body}>{children}</div>;
}

export function PanelFoot({ children }: { children: ReactNode }) {
  return <div className={styles.foot}>{children}</div>;
}

export type Fact = [label: string, value: ReactNode] | null | false;

export function Facts({ items, narrow }: { items: Fact[]; narrow?: boolean }) {
  return (
    <dl className={cx(styles.facts, narrow && styles.narrow)}>
      {items.map((item) =>
        item ? (
          <div key={item[0]}>
            <dt>{item[0]}</dt>
            <dd>{item[1]}</dd>
          </div>
        ) : null
      )}
    </dl>
  );
}

/** Main content with a column of facts on the right. */
export function Columns({ children, aside }: { children: ReactNode; aside: ReactNode }) {
  return (
    <div className={styles.columns}>
      <div className={styles.stack}>{children}</div>
      <div className={styles.stack}>{aside}</div>
    </div>
  );
}

export function PageStack({ children }: { children: ReactNode }) {
  return <div className={styles.stack}>{children}</div>;
}
