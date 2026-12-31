"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { apiFetch } from "@/lib/api";
import type { NameLookup } from "@/lib/types";

const DELAY_MS = 600;

/** Looks up a name shortly after somebody stopped typing. `lookup` is null until there is an answer for exactly this name. */
export function useNameLookup(name: string | null) {
  const [found, setFound] = useState<NameLookup | null>(null);
  const [busy, setBusy] = useState(false);
  const wanted = useRef(name);
  wanted.current = name;

  const load = useCallback(async (value: string, fresh: boolean) => {
    setBusy(true);
    try {
      const answer = await apiFetch<NameLookup>(`/api/v1/domains/lookup?name=${encodeURIComponent(value)}${fresh ? "&fresh=true" : ""}`);
      if (wanted.current === value) setFound(answer);
    } catch {
      if (wanted.current === value) setFound(null);
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    if (!name) return;
    const timer = window.setTimeout(() => void load(name, false), DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [name, load]);

  return {
    lookup: found && found.name === name ? found : null,
    busy,
    again: useCallback(async () => {
      if (wanted.current) await load(wanted.current, true);
    }, [load])
  };
}
