"use client";

import { useState } from "react";

import { useSubmit } from "@/components/auth/use-submit";
import { AuthenticatorSetup } from "@/components/security/authenticator-setup";
import { RecoveryCodes } from "@/components/security/recovery-codes";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { Form, TextField } from "@/components/ui/field";
import { LoadError, Notice } from "@/components/ui/notice";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { toast } from "@/components/ui/toast";
import { disableMFA, regenerateRecoveryCodes } from "@/lib/auth";
import type { MFAStatus } from "@/lib/types";
import styles from "./security.module.css";

const FORM = "recovery-form";

export function AuthenticatorPanel({ status, error, reload }: { status: MFAStatus | null; error: string | null; reload: () => Promise<void> }) {
  const [open, setOpen] = useState<"setup" | "codes" | "off" | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const [code, setCode] = useState("");
  const { busy, error: refused, setError, run } = useSubmit();

  const show = (next: "setup" | "codes" | "off") => {
    setCode("");
    setError(null);
    setOpen(next);
  };
  const confirm = async (action: () => Promise<unknown>, failure: string) => {
    if (!code.trim()) {
      setError("Enter a code from your app.");
      return;
    }
    if (await run("confirm", action, failure)) {
      setOpen(null);
      await reload();
    }
  };
  const renew = () =>
    confirm(async () => setCodes((await regenerateRecoveryCodes(code.trim())).recovery_codes), "The codes could not be created.");
  const turnOff = () =>
    confirm(async () => {
      await disableMFA(code.trim());
      toast.success("Authenticator turned off");
    }, "The authenticator could not be turned off.");

  const left = `${status?.recovery_code_count ?? 0} left`;
  const field = (
    <TextField label="Current code" hint="From your app, or a recovery code" autoComplete="one-time-code" value={code} onChange={setCode} mono />
  );

  return (
    <Panel>
      <PanelHead title="Authenticator app">
        {status && !status.enabled ? <Button onClick={() => show("setup")}>Set up authenticator</Button> : null}
        {status?.enabled ? (
          <Button variant="danger" onClick={() => show("off")}>
            Turn off
          </Button>
        ) : null}
      </PanelHead>
      {error ? <LoadError message={error} onRetry={() => void reload()} /> : status ? null : <LoadingRows rows={1} />}
      {status?.enabled ? (
        <Facts
          items={[
            ["Status", <Status key="status" tone="ok">On</Status>],
            [
              "Recovery codes",
              <span key="codes" className={styles.count}>
                {status.recovery_code_count > 2 ? left : <Status tone="warn">{left}</Status>}
                <Button variant="link" onClick={() => show("codes")}>
                  Create new ones
                </Button>
              </span>
            ]
          ]}
        />
      ) : null}

      <Drawer open={open === "setup"} onClose={() => setOpen(null)} title="Set up authenticator">
        <AuthenticatorSetup
          onEnabled={(created) => {
            setOpen(null);
            setCodes(created);
            void reload();
          }}
        />
      </Drawer>

      <Drawer
        open={open === "codes"}
        onClose={() => setOpen(null)}
        title="New recovery codes"
        footer={<DrawerButtons form={FORM} busy={busy !== null} onCancel={() => setOpen(null)} submitLabel="Create" />}
      >
        <Form id={FORM} onSubmit={() => void renew()}>
          {refused ? <Notice>{refused}</Notice> : null}
          {field}
        </Form>
      </Drawer>

      <ConfirmDialog
        open={open === "off"}
        onClose={() => setOpen(null)}
        onConfirm={() => void turnOff()}
        title="Turn off the authenticator?"
        confirmLabel="Turn off"
        busy={busy !== null}
      >
        <Form onSubmit={() => void turnOff()}>
          {refused ? <Notice>{refused}</Notice> : null}
          {field}
        </Form>
      </ConfirmDialog>

      <Dialog
        sticky
        open={codes !== null}
        onClose={() => setCodes(null)}
        title="Recovery codes"
        footer={
          <Button variant="primary" onClick={() => setCodes(null)}>
            Done
          </Button>
        }
      >
        <div className={styles.setup}>
          <p>Save these now, they are shown only once. Each one works once if you lose your authenticator.</p>
          {codes ? <RecoveryCodes codes={codes} /> : null}
        </div>
      </Dialog>
    </Panel>
  );
}
