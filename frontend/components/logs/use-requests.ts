"use client";

import { useCallback, useEffect, useState } from "react";

import { ApiError, apiFetch } from "@/lib/api";
import { type RequestFilters, type RequestPage, requestQuery, withNewer, withOlder } from "./request-search";

const PAGE_SIZE = 200;
/** The hub answers with the next request, or with nothing after this time. */
const WAIT_SECONDS = 20;
const PAUSE_MS = 1000;
const RETRY_MS = 5000;

const pause = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const timer = window.setTimeout(resolve, ms);
    signal.addEventListener("abort", () => {
      window.clearTimeout(timer);
      resolve();
    });
  });

function visible(signal: AbortSignal) {
  if (!document.hidden) return Promise.resolve();
  return new Promise<void>((resolve) => {
    const check = () => {
      if (!document.hidden) resolve();
    };
    document.addEventListener("visibilitychange", check, { signal });
    signal.addEventListener("abort", () => resolve());
  });
}

const messageOf = (err: unknown, fallback: string) => (err instanceof ApiError ? err.message : fallback);

export function useRequests(filters: RequestFilters, live: boolean) {
  const query = new URLSearchParams({ limit: String(PAGE_SIZE), ...requestQuery(filters) }).toString();
  const [data, setData] = useState<(RequestPage & { query: string }) | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loadingOlder, setLoadingOlder] = useState(false);

  const fetchPage = useCallback(
    async (more = "", signal?: AbortSignal) => ({ ...(await apiFetch<RequestPage>(`/api/v1/access-logs?${query}${more}`, { signal })), query }),
    [query]
  );

  const load = useCallback(
    async (signal?: AbortSignal) => {
      try {
        const page = await fetchPage("", signal);
        if (signal?.aborted) return;
        setData(page);
        setError(null);
      } catch (err) {
        if (!signal?.aborted) setError(messageOf(err, "The requests could not be loaded."));
      }
    },
    [fetchPage]
  );

  useEffect(() => {
    const abort = new AbortController();
    void load(abort.signal);
    return () => abort.abort();
  }, [load]);

  const newest = data?.query === query ? data.newest : undefined;
  useEffect(() => {
    if (!live || !newest) return;
    const abort = new AbortController();
    const { signal } = abort;
    const follow = async () => {
      let after = newest;
      while (!signal.aborted) {
        await visible(signal);
        if (signal.aborted) return;
        try {
          const page = await fetchPage(`&wait=${WAIT_SECONDS}&after=${encodeURIComponent(after)}`, signal);
          if (signal.aborted) return;
          setError(null);
          if (page.items.length > 0) {
            await pause(PAUSE_MS, signal);
            if (!signal.aborted) setData((current) => (current?.query === query ? { ...withNewer(current, page), query } : current));
            return;
          }
          after = page.newest ?? after;
        } catch (err) {
          if (signal.aborted) return;
          setError(messageOf(err, "The requests could not be loaded."));
          await pause(RETRY_MS, signal);
        }
      }
    };
    void follow();
    return () => abort.abort();
  }, [live, newest, query, fetchPage]);

  const loadOlder = async () => {
    if (!data?.next) return;
    setLoadingOlder(true);
    try {
      const page = await fetchPage(`&cursor=${encodeURIComponent(data.next)}`);
      setData((current) => (current?.query === query && current.next === data.next ? { ...withOlder(current, page), query } : current));
      setError(null);
    } catch (err) {
      setError(messageOf(err, "Older requests could not be loaded."));
    } finally {
      setLoadingOlder(false);
    }
  };

  return { data, error, reload: () => load(), loadOlder, loadingOlder, query };
}
