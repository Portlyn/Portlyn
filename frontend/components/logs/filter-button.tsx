"use client";

import { Popover } from "@base-ui/react/popover";
import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import styles from "./logs.module.css";

export function FilterButton({ active, onReset, children }: { active: number; onReset: () => void; children: ReactNode }) {
  return (
    <Popover.Root>
      <Popover.Trigger render={<Button />}>{active > 0 ? `Filters (${active})` : "Filters"}</Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner className={styles.layer} align="end" sideOffset={6} collisionPadding={12}>
          <Popover.Popup className={styles.popup} aria-label="Filters">
            <div className={styles.filters}>
              {children}
              <footer>
                <Button variant="quiet" disabled={active === 0} onClick={onReset}>
                  Reset
                </Button>
                <Popover.Close render={<Button />}>Done</Popover.Close>
              </footer>
            </div>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
