"use client";

import { useState } from "react";

import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

export interface SettingsForm<S, F> {
  settings: S;
  form: F;
  update: (next: Partial<F>) => void;
  /**
   * Sends only the given fields. Edits to other fields stay unsaved. An error
   * that `refused` takes care of is not shown as a toast.
   */
  save: (payload: { [K in keyof F]?: unknown }, refused?: (err: unknown) => boolean) => Promise<void>;
  busy: boolean;
}

export function useSettingsForm<S, F extends object>(path: string, toForm: (settings: S) => F) {
  const { data, error, reload } = useResource(() => apiFetch<S>(path), "The settings could not be loaded.");
  const [edits, setEdits] = useState<Partial<F>>({});
  const { busy, run } = useAction();

  const save: SettingsForm<S, F>["save"] = async (payload, refused) => {
    let saved = false;
    await run(async () => {
      try {
        await apiFetch(path, { method: "PATCH", body: JSON.stringify(payload) });
        saved = true;
      } catch (err) {
        if (!refused?.(err)) throw err;
      }
      await reload();
    }, "The settings could not be saved.");
    if (saved) {
      setEdits((current) => Object.fromEntries(Object.entries(current).filter(([key]) => !(key in payload))) as Partial<F>);
      toast.success("Saved.");
    }
  };

  const loaded: SettingsForm<S, F> | null = data && {
    settings: data,
    form: { ...toForm(data), ...edits },
    update: (next) => setEdits((current) => ({ ...current, ...next })),
    save,
    busy
  };
  return { loaded, error, reload };
}

export function wholeNumber(value: string, min: number, max: number) {
  const parsed = Number(value.trim());
  return value.trim() !== "" && Number.isInteger(parsed) && parsed >= min && parsed <= max ? parsed : null;
}
