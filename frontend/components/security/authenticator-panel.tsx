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
import { useT } from "@/lib/language";
import type { MFAStatus } from "@/lib/types";
import styles from "./security.module.css";

const FORM = "recovery-form";

export function AuthenticatorPanel({ status, error, reload }: { status: MFAStatus | null; error: string | null; reload: () => Promise<void> }) {
  const t = useT();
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
      setError(t("app.enterCode"));
      return;
    }
    if (await run("confirm", action, failure)) {
      setOpen(null);
      await reload();
    }
  };
  const renew = () =>
    confirm(async () => setCodes((await regenerateRecoveryCodes(code.trim())).recovery_codes), t("recovery.createFailed"));
  const turnOff = () =>
    confirm(async () => {
      await disableMFA(code.trim());
      toast.success(t("app.turnedOff"));
    }, t("app.offFailed"));

  const left = t("recovery.left", { count: status?.recovery_code_count ?? 0 });
  const field = (
    <TextField label={t("app.currentCode")} hint={t("app.currentCodeHint")} autoComplete="one-time-code" value={code} onChange={setCode} mono />
  );

  return (
    <Panel>
      <PanelHead title={t("app.title")}>
        {status && !status.enabled ? <Button onClick={() => show("setup")}>{t("app.setUp")}</Button> : null}
        {status?.enabled ? (
          <Button variant="danger" onClick={() => show("off")}>
            {t("app.turnOff")}
          </Button>
        ) : null}
      </PanelHead>
      {error ? <LoadError message={error} onRetry={() => void reload()} /> : status ? null : <LoadingRows rows={1} />}
      {status?.enabled ? (
        <Facts
          items={[
            [t("app.status"), <Status key="status" tone="ok">{t("app.on")}</Status>],
            [
              t("recovery.title"),
              <span key="codes" className={styles.count}>
                {status.recovery_code_count > 2 ? left : <Status tone="warn">{left}</Status>}
                <Button variant="link" onClick={() => show("codes")}>
                  {t("recovery.createNew")}
                </Button>
              </span>
            ]
          ]}
        />
      ) : null}

      <Drawer open={open === "setup"} onClose={() => setOpen(null)} title={t("app.setUp")}>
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
        title={t("recovery.newTitle")}
        footer={<DrawerButtons form={FORM} busy={busy !== null} onCancel={() => setOpen(null)} submitLabel={t("recovery.create")} />}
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
        title={t("app.confirmOff")}
        confirmLabel={t("app.turnOff")}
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
        title={t("recovery.title")}
        footer={
          <Button variant="primary" onClick={() => setCodes(null)}>
            {t("action.done")}
          </Button>
        }
      >
        <div className={styles.setup}>
          <p>{t("recovery.saveNow")}</p>
          {codes ? <RecoveryCodes codes={codes} /> : null}
        </div>
      </Dialog>
    </Panel>
  );
}
