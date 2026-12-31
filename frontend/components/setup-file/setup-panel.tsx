"use client";

import { useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/dialog";
import { Notice } from "@/components/ui/notice";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { toast } from "@/components/ui/toast";
import { ApiError, apiDownload, apiFetch } from "@/lib/api";
import { changeTitle, fieldText, type SetupResult, useSetupFile } from "@/lib/setup-file";
import { useAction } from "@/lib/use-action";
import styles from "./setup-file.module.css";

type Preview = { name: string; text: string; result?: SetupResult; problem?: string };

function send(text: string, dryRun: boolean) {
  return apiFetch<SetupResult>(`/api/v1/setup-file/apply?dry_run=${dryRun}`, {
    method: "POST",
    headers: { "Content-Type": "application/yaml" },
    body: text
  });
}

export function SetupPanel() {
  const setup = useSetupFile();
  const input = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false);
  const [preview, setPreview] = useState<Preview | null>(null);
  const { busy, run } = useAction();

  const choose = async (file: File) => {
    const text = await file.text();
    try {
      setPreview({ name: file.name, text, result: await send(text, true) });
    } catch (error) {
      setPreview({ name: file.name, text, problem: error instanceof ApiError ? error.message : "The file could not be checked." });
    }
    setOpen(true);
  };

  const apply = async () => {
    if (preview && (await run(() => send(preview.text, false), "The file could not be applied."))) {
      setOpen(false);
      toast.success("Applied.");
    }
  };

  const changes = preview?.result?.changes ?? [];
  return (
    <Panel>
      <PanelHead title="Setup as a file">
        <input
          ref={input}
          className={styles.input}
          type="file"
          accept=".yaml,.yml"
          aria-label="Setup file"
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = "";
            if (file) void choose(file);
          }}
        />
        <Button onClick={() => input.current?.click()}>Apply file</Button>
        <Button
          busy={busy}
          onClick={() => void run(() => apiDownload("/api/v1/setup-file/export", {}, "portlyn.yaml"), "The setup could not be downloaded.")}
        >
          Download
        </Button>
      </PanelHead>
      {setup?.file ? (
        <Facts
          items={[
            [
              "Follows",
              <Status key="file" tone={setup.problem ? "warn" : "ok"}>
                {setup.file}
              </Status>
            ],
            setup.problem !== undefined && [
              "Problem",
              <span key="problem" className={styles.problem}>
                {setup.problem}
              </span>
            ],
            setup.notes.length > 0 && [
              "Notes",
              <span key="notes" className={styles.problem}>
                {setup.notes.join("\n")}
              </span>
            ]
          ]}
        />
      ) : null}
      <Drawer
        open={open}
        onClose={() => setOpen(false)}
        title={preview?.name ?? ""}
        footer={
          <>
            <Button onClick={() => setOpen(false)}>{changes.length > 0 ? "Cancel" : "Close"}</Button>
            {changes.length > 0 ? (
              <Button variant="primary" busy={busy} onClick={() => void apply()}>
                Apply
              </Button>
            ) : null}
          </>
        }
      >
        {preview?.problem ? (
          <Notice>
            <span className={styles.problem}>{preview.problem}</span>
          </Notice>
        ) : null}
        {preview?.result && changes.length === 0 ? <p>Nothing to change.</p> : null}
        {preview?.result?.notes.map((note) => (
          <Notice key={note} tone="warn">
            {note}
          </Notice>
        ))}
        <ul className={styles.changes}>
          {changes.map((change) => (
            <li key={`${change.section}-${change.id}-${change.name}`}>
              <strong>{changeTitle(change)}</strong>
              <ul>
                {change.fields?.map((field) => (
                  <li key={field.name}>{fieldText(field)}</li>
                ))}
              </ul>
            </li>
          ))}
        </ul>
      </Drawer>
    </Panel>
  );
}
