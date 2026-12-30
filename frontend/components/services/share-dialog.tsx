"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Dialog, DrawerButtons } from "@/components/ui/dialog";
import { Form, TextField } from "@/components/ui/field";
import { CopyLine } from "@/components/ui/notice";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "share-form";
const HOUR = 3600;
const durations = [
  { value: String(2 * HOUR), label: "2 hours" },
  { value: String(24 * HOUR), label: "1 day" },
  { value: String(7 * 24 * HOUR), label: "1 week" },
  { value: String(30 * 24 * HOUR), label: "30 days" }
];

export function ShareDialog({ service, open, onClose }: { service: Service; open: boolean; onClose: () => void }) {
  const [duration, setDuration] = useState(durations[0].value);
  const [label, setLabel] = useState("");
  const [link, setLink] = useState<{ url: string; expires_at: string } | null>(null);
  const { busy, run } = useAction();

  const close = () => {
    onClose();
    setLink(null);
    setLabel("");
  };

  const create = () =>
    run(async () => {
      setLink(
        await apiFetch<{ url: string; expires_at: string }>(`/api/v1/services/${service.id}/magic-link`, {
          method: "POST",
          body: JSON.stringify({ ttl_seconds: Number(duration), label: label.trim() })
        })
      );
    }, "The link could not be created.");

  return (
    <Dialog
      open={open}
      onClose={close}
      sticky={link !== null}
      title={`Share ${service.name}`}
      footer={
        link ? (
          <Button variant="primary" onClick={close}>
            Done
          </Button>
        ) : (
          <DrawerButtons form={FORM} busy={busy} onCancel={close} submitLabel="Create link" />
        )
      }
    >
      {link ? (
        <>
          <CopyLine value={link.url} label="Copy link" />
          <br />
          <p>Works once, without signing in, until {formatDateTime(link.expires_at)}.</p>
        </>
      ) : (
        <Form id={FORM} onSubmit={() => void create()}>
          <Select label="Valid for" value={duration} onChange={(value) => setDuration(value ?? durations[0].value)} options={durations} />
          <TextField label="For whom" placeholder="Shown in the audit log" value={label} onChange={setLabel} />
        </Form>
      )}
    </Dialog>
  );
}
