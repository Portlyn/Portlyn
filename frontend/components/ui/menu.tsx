"use client";

import { Menu as BaseMenu } from "@base-ui/react/menu";
import { IconDots } from "@tabler/icons-react";
import Link from "next/link";
import type { ReactElement, ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { cx } from "@/lib/cx";
import styles from "./menu.module.css";

export type MenuEntry =
  | {
      label: string;
      icon?: ReactNode;
      onSelect?: () => void;
      href?: string;
      external?: boolean;
      danger?: boolean;
      disabled?: boolean;
    }
  | "line"
  | null
  | false;

export function Menu({ trigger, entries, side }: { trigger: ReactElement; entries: MenuEntry[]; side?: "top" | "bottom" }) {
  return (
    <BaseMenu.Root>
      <BaseMenu.Trigger render={trigger} />
      <BaseMenu.Portal>
        <BaseMenu.Positioner className={styles.layer} side={side} align="end" sideOffset={4}>
          <BaseMenu.Popup className={styles.popup}>
            {entries.map((entry, index) => {
              if (!entry) {
                return null;
              }
              if (entry === "line") {
                return <BaseMenu.Separator key={index} className={styles.line} />;
              }
              const className = cx(styles.item, entry.danger && styles.danger);
              if (entry.href) {
                return (
                  <BaseMenu.Item
                    key={entry.label}
                    className={className}
                    disabled={entry.disabled}
                    nativeButton={false}
                    render={
                      entry.external ? (
                        <a href={entry.href} target="_blank" rel="noopener noreferrer" />
                      ) : (
                        <Link href={entry.href} />
                      )
                    }
                  >
                    {entry.icon}
                    {entry.label}
                  </BaseMenu.Item>
                );
              }
              return (
                <BaseMenu.Item key={entry.label} className={className} disabled={entry.disabled} onClick={entry.onSelect}>
                  {entry.icon}
                  {entry.label}
                </BaseMenu.Item>
              );
            })}
          </BaseMenu.Popup>
        </BaseMenu.Positioner>
      </BaseMenu.Portal>
    </BaseMenu.Root>
  );
}

/** The "..." button at the end of a table row or in a page header. */
export function RowMenu({ label, entries }: { label: string; entries: MenuEntry[] }) {
  return (
    <Menu
      trigger={
        <Button variant="quiet" iconOnly aria-label={label}>
          <IconDots />
        </Button>
      }
      entries={entries}
    />
  );
}
