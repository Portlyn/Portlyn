"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Form, PasswordField } from "@/components/ui/field";
import { type Fact, Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { apiDownload } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { formatBytes } from "@/lib/port-forwards";
import type { BackupStatus } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "backup-form";
const SHORTEST = 8;

function facts({ enabled, keep, directory, failure, items }: BackupStatus): Fact[] {
  const latest = items[0];
  return [
    ["Every night", enabled ? `On, keeps the last ${keep}` : "Off"],
    [
      "Last copy",
      failure ? (
        <Status key="failure" tone="bad">
          {failure}
        </Status>
      ) : latest ? (
        `${formatDateTime(latest.created)}, ${formatBytes(latest.size)}`
      ) : (
        "None yet"
      )
    ],
    enabled && ["Folder on the server", directory]
  ];
}

export function BackupPanel({ backups }: { backups: BackupStatus }) {
  const [open, setOpen] = useState(false);
  const [passphrase, setPassphrase] = useState("");
  const [checked, setChecked] = useState(false);
  const { busy, run } = useAction();
  const tooShort = [...passphrase].length < SHORTEST;

  const download = async () => {
    setChecked(true);
    if (tooShort) return;
    const done = await run(
      () => apiDownload("/api/v1/system/backup", { method: "POST", body: JSON.stringify({ passphrase }) }, "portlyn.backup"),
      "The backup could not be made."
    );
    if (done) setOpen(false);
  };

  return (
    <Panel>
      <PanelHead title="Backup">
        <Button
          onClick={() => {
            setPassphrase("");
            setChecked(false);
            setOpen(true);
          }}
        >
          Download
        </Button>
      </PanelHead>
      <Facts items={facts(backups)} />
      <Drawer
        open={open}
        onClose={() => setOpen(false)}
        title="Download backup"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={() => setOpen(false)} submitLabel="Download" />}
      >
        <Form id={FORM} onSubmit={() => void download()}>
          <PasswordField
            label="Passphrase"
            hint="Needed to restore the backup"
            autoComplete="new-password"
            value={passphrase}
            onChange={setPassphrase}
            error={checked && tooShort ? `At least ${SHORTEST} characters` : undefined}
          />
        </Form>
      </Drawer>
    </Panel>
  );
}
