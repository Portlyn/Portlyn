"use client";

import { useCallback, useRef, useState } from "react";

import { authMessage } from "@/components/auth/messages";

/** Runs one request at a time. `busy` names the running one, so the right button can show it. */
export function useSubmit() {
  const running = useRef(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const run = useCallback(async (name: string, action: () => Promise<unknown>, failure: string) => {
    if (running.current) return false;
    running.current = true;
    setBusy(name);
    setError(null);
    try {
      await action();
      return true;
    } catch (err) {
      setError(authMessage(err, failure));
      return false;
    } finally {
      running.current = false;
      setBusy(null);
    }
  }, []);

  return { busy, error, setError, run };
}
