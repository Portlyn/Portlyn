"use client";

import { useCallback, useState } from "react";

import { toast } from "@/components/ui/toast";

/** Runs one request at a time and shows a toast when it fails. Resolves to whether it worked. */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const run = useCallback(async (action: () => Promise<unknown>, failure: string) => {
    setBusy(true);
    try {
      await action();
      return true;
    } catch (err) {
      toast.error(err, failure);
      return false;
    } finally {
      setBusy(false);
    }
  }, []);
  return { busy, run };
}
