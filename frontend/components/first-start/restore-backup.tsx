"use client";

import { useRef, useState } from "react";

import { useSubmit } from "@/components/auth/use-submit";
import { restoreBackup, waitForHub } from "@/components/first-start/api";
import { Button } from "@/components/ui/button";
import { Field, Form, PasswordField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { getAuthConfig } from "@/lib/auth";

export function RestoreBackup({ code }: { code: string }) {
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
        void run("restore", restore, "The backup could not be sent.");
      }}
    >
      <Field label="Backup" error={checked && !file && "Choose a file"}>
        {({ id, describedBy }) => (
          <>
            <Button id={id} aria-describedby={describedBy} wide onClick={() => picker.current?.click()}>
              {file ? file.name : "Choose file"}
            </Button>
            <input
              ref={picker}
              type="file"
              hidden
              aria-label="Backup file"
              onChange={(event) => setFile(event.currentTarget.files?.[0] ?? null)}
            />
          </>
        )}
      </Field>
      <PasswordField
        label="Passphrase"
        name="passphrase"
        autoComplete="off"
        value={passphrase}
        onChange={setPassphrase}
        error={checked && !passphrase && "Enter the passphrase of the backup"}
        large
      />
      {error ? <Notice>{error}</Notice> : null}
      <Button type="submit" variant="primary" wide busy={busy !== null}>
        Restore
      </Button>
    </Form>
  );
}
