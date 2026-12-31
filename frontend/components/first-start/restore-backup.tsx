"use client";

import { useRef, useState } from "react";

import { useSubmit } from "@/components/auth/use-submit";
import { restoreBackup, waitForHub } from "@/components/first-start/api";
import { Button } from "@/components/ui/button";
import { Field, Form, PasswordField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { getAuthConfig } from "@/lib/auth";
import { useT } from "@/lib/language";

export function RestoreBackup({ code }: { code: string }) {
  const t = useT();
  const { busy, error, run } = useSubmit();
  const picker = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [passphrase, setPassphrase] = useState("");
  const [checked, setChecked] = useState(false);
  const restored = useRef(false);

  const restore = async () => {
    if (!restored.current) {
      await restoreBackup(code, file!, passphrase);
      restored.current = true;
    }
    await waitForHub(getAuthConfig);
    window.location.replace("/login");
  };

  return (
    <Form
      onSubmit={() => {
        setChecked(true);
        if (!file || !passphrase) return;
        void run("restore", restore, t("start.sendFailed"));
      }}
    >
      <Field label={t("start.backup")} error={checked && !file && t("start.chooseFile")}>
        {({ id, describedBy }) => (
          <>
            <Button id={id} aria-describedby={describedBy} wide onClick={() => picker.current?.click()}>
              {file ? file.name : t("start.chooseFile")}
            </Button>
            <input
              ref={picker}
              type="file"
              hidden
              aria-label={t("start.backup")}
              onChange={(event) => setFile(event.currentTarget.files?.[0] ?? null)}
            />
          </>
        )}
      </Field>
      <PasswordField
        label={t("start.passphrase")}
        name="passphrase"
        autoComplete="off"
        value={passphrase}
        onChange={setPassphrase}
        error={checked && !passphrase && t("start.enterPassphrase")}
        large
      />
      {error ? <Notice>{error}</Notice> : null}
      <Button type="submit" variant="primary" wide busy={busy !== null}>
        {t("start.restore")}
      </Button>
    </Form>
  );
}
