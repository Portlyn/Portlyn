"use client";

import { type ReactNode, useState } from "react";

import { ConfirmDialog } from "@/components/ui/dialog";
import { toast } from "@/components/ui/toast";
import { ApiError, apiFetch } from "@/lib/api";
import { useLayer } from "@/lib/use-layer";

interface Change {
  domainID: number;
  names: string[];
  /** What is in the way right now. */
  reason?: string;
}

/** Creates records at the DNS provider. Render `dialog`, it asks before anything existing is replaced. */
export function useRecords(onDone: () => Promise<unknown>): {
  busy: boolean;
  create: (change: Change, replace: boolean) => Promise<void>;
  dialog: ReactNode;
} {
  const [busy, setBusy] = useState(false);
  const question = useLayer<Change>();

  const send = async (change: Change, replace: boolean) => {
    setBusy(true);
    try {
      await apiFetch(`/api/v1/domains/${change.domainID}/dns`, { method: "POST", body: JSON.stringify({ names: change.names, replace }) });
      question.close();
      await onDone();
    } catch (err) {
      if (err instanceof ApiError && err.code === "record_exists") {
        question.show({ ...change, reason: err.message });
      } else {
        toast.error(err, "The record could not be created.");
      }
    } finally {
      setBusy(false);
    }
  };

  return {
    busy,
    create: async (change, replace) => (replace ? question.show(change) : send(change, false)),
    dialog: (
      <ConfirmDialog
        open={question.open}
        onClose={question.close}
        onConfirm={() => question.item && void send(question.item, true)}
        title={`Replace the record of ${question.item?.names.join(" and ")}?`}
        confirmLabel="Replace"
        busy={busy}
      >
        <p>{question.item?.reason ? `${question.item.reason}. ` : ""}What runs at the old address is no longer found under this name.</p>
      </ConfirmDialog>
    )
  };
}
