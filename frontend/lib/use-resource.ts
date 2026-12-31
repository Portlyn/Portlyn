"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { ApiError } from "@/lib/api";
import { speaksEnglish } from "@/lib/language";

/**
 * Loads data for a page. `data` stays null until the first answer and keeps the
 * last good value while reloading. With `refreshMs` it reloads in the
 * background as long as the tab is visible.
 */
export function useResource<T>(load: () => Promise<T>, fallback: string, refreshMs?: number) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const loadRef = useRef(load);
  loadRef.current = load;

  const reload = useCallback(async () => {
    try {
      setData(await loadRef.current());
      setError(null);
    } catch (err) {
      setError(err instanceof ApiError && speaksEnglish() ? err.message : fallback);
    }
  }, [fallback]);

  useEffect(() => {
    void reload();
    if (!refreshMs) return;
    const timer = window.setInterval(() => {
      if (!document.hidden) {
        void reload();
      }
    }, refreshMs);
    return () => window.clearInterval(timer);
  }, [refreshMs, reload]);

  return { data, error, reload, setData };
}
