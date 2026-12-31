"use client";

import { IconLock } from "@tabler/icons-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Facts } from "@/components/ui/panel";
import { useAction } from "@/lib/use-action";
import { loadLockdown, setLockdown, useLockdown } from "./use-lockdown";

const names = (list: string[]) => list.join(", ") || "None";

export function LockdownButton() {
  const lockdown = useLockdown();
  const [open, setOpen] = useState(false);
  const { busy, run } = useAction();
  if (lockdown?.active) return null;

  const show = () => run(loadLockdown, "The lockdown could not be prepared.").then((done) => setOpen(done));
  const start = async () => {
    if (await run(() => setLockdown(true), "The lockdown could not be started.")) setOpen(false);
  };
  return (
    <>
      <Button busy={busy && !open} onClick={() => void show()}>
        <IconLock />
        Lockdown
      </Button>
      <ConfirmDialog
        open={open}
        onClose={() => setOpen(false)}
        onConfirm={() => void start()}
        title="Let in only people with an account?"
        confirmLabel="Start lockdown"
        busy={busy}
      >
        {lockdown ? (
          <Facts
            items={[
              ["Asks to sign in", names(lockdown.services)],
              ["Ports closed", names(lockdown.ports)],
              ["Stays open", names(lockdown.stays_open)]
            ]}
          />
        ) : null}
        <p>Shared links, join links, keys, PINs and codes by email stop working until you end it. A device certificate no longer replaces the sign-in.</p>
      </ConfirmDialog>
    </>
  );
}
