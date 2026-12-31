"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { ApiError, apiFetch } from "@/lib/api";

/** Loads a URL again whenever it changes and ignores answers that arrive too late. */
export function useQuery<T>(url: string, fallback: string) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const latest = useRef("");

  useEffect(() => {
    latest.current = url;
    apiFetch<T>(url)
      .then((answer) => {
        if (latest.current !== url) return;
        setData(answer);
        setError(null);
      })
      .catch((err: unknown) => {
        if (latest.current === url) setError(err instanceof ApiError ? err.message : fallback);
      });
  }, [url, fallback, attempt]);

  const reload = useCallback(() => setAttempt((count) => count + 1), []);
  return { data, error, reload };
}
