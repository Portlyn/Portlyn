"use client";

import { useState } from "react";

import { plural } from "@/components/domains/plural";
import { Button } from "@/components/ui/button";
import { Dialog, DrawerButtons } from "@/components/ui/dialog";
import { FieldRow, Form, TextField } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { QrCode } from "@/components/ui/qr-code";
import { Select } from "@/components/ui/select";
import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { dayOf, type End, endOf, endOfNight, MAX_PEOPLE, type People, peopleOf, type SharedLink, type ShareDraft } from "./sharing";

const FORM = "share-form";
const clock = new Intl.DateTimeFormat("de-DE", { timeStyle: "short" });

const fresh: ShareDraft = { name: "", end: "tonight", date: "", people: "one", count: "5" };

const peopleLabels: Array<{ value: People; label: string }> = [
  { value: "one", label: "One person" },
  { value: "several", label: "Several people" },
  { value: "any", label: "Anyone with the link" }
];

function terms(link: SharedLink) {
  const who = link.max_uses === 0 ? "Anyone with the link" : link.max_uses === 1 ? "One person" : plural(link.max_uses, "visitor");
  return `${who}, ${link.expires_at ? `until ${formatDateTime(link.expires_at)}` : "no end"}`;
}

async function offerToApps(title: string, url: string) {
  try {
    await navigator.share({ title, url });
  } catch (error) {
    if (!(error instanceof DOMException && error.name === "AbortError")) {
      toast.error(error, "The link could not be passed on.");
    }
  }
}

export function ShareDialog({ service, open, onClose, onShared }: { service: Service; open: boolean; onClose: () => void; onShared: () => void }) {
  const [draft, setDraft] = useState(fresh);
  const [checked, setChecked] = useState(false);
  const [link, setLink] = useState<(SharedLink & { url: string }) | null>(null);
  const { busy, run } = useAction();
  const update = (next: Partial<ShareDraft>) => setDraft((current) => ({ ...current, ...next }));

  const now = new Date();
  const errors = {
    date: endOf(draft, now) === undefined ? "Today or later" : null,
    count: peopleOf(draft) === undefined ? `A number up to ${MAX_PEOPLE}` : null
  };

  const close = () => {
    onClose();
    setLink(null);
    setDraft(fresh);
    setChecked(false);
  };

  const create = () => {
    const expires = endOf(draft, new Date());
    const people = peopleOf(draft);
    if (expires === undefined || people === undefined) {
      setChecked(true);
      return;
    }
    void run(async () => {
      const body = JSON.stringify({ name: draft.name.trim(), expires_at: expires?.toISOString() ?? null, max_uses: people });
      setLink(await apiFetch<SharedLink & { url: string }>(`/api/v1/services/${service.id}/links`, { method: "POST", body }));
      onShared();
    }, "The link could not be created.");
  };

  const ends: Array<{ value: End; label: string }> = [
    { value: "tonight", label: `Tonight, ${clock.format(endOfNight(now))}` },
    { value: "day", label: "In 1 day" },
    { value: "week", label: "In 1 week" },
    { value: "date", label: "On a date" },
    { value: "never", label: "No end" }
  ];

  return (
    <Dialog
      open={open}
      onClose={close}
      sticky={link !== null}
      title={`Share ${service.name}`}
      footer={
        link ? (
          <>
            {typeof navigator.share === "function" ? <Button onClick={() => void offerToApps(service.name, link.url)}>Share</Button> : null}
            <Button variant="primary" onClick={close}>
              Done
            </Button>
          </>
        ) : (
          <DrawerButtons form={FORM} busy={busy} onCancel={close} submitLabel="Create link" />
        )
      }
    >
      {link ? (
        <Form>
          <Notice tone="warn">This link is shown only once.</Notice>
          <QrCode value={link.url} label="QR code with the link" />
          <CopyLine value={link.url} label="Copy link" />
          <p>{terms(link)}</p>
        </Form>
      ) : (
        <Form id={FORM} onSubmit={create}>
          <TextField label="Name" placeholder="Birthday" maxLength={100} value={draft.name} onChange={(name) => update({ name })} />
          <FieldRow>
            <Select label="Ends" value={draft.end} onChange={(end) => update({ end: (end ?? fresh.end) as End })} options={ends} />
            {draft.end === "date" ? (
              <TextField
                label="Last day"
                type="date"
                min={dayOf(now)}
                value={draft.date}
                onChange={(date) => update({ date })}
                error={checked && errors.date}
              />
            ) : null}
          </FieldRow>
          <FieldRow>
            <Select label="For" value={draft.people} onChange={(people) => update({ people: (people ?? fresh.people) as People })} options={peopleLabels} />
            {draft.people === "several" ? (
              <TextField
                label="Number of people"
                type="number"
                inputMode="numeric"
                min={1}
                max={MAX_PEOPLE}
                value={draft.count}
                onChange={(count) => update({ count })}
                error={checked && errors.count}
              />
            ) : null}
          </FieldRow>
        </Form>
      )}
    </Dialog>
  );
}
