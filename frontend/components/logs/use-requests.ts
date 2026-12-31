"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { ApiError, apiFetch } from "@/lib/api";
import type { AccessLogEntry } from "@/lib/types";
import { entryKey, joinPages, mergeEntries, type RequestFilters, requestQueries } from "./request-search";

const PAGE_SIZE = 200;
const REFRESH_MS = 5000;

interface Loaded {
  items: AccessLogEntry[];
  more: boolean;
  enabled: boolean;
}

async function fetchPage(filters: RequestFilters, before?: string): Promise<Loaded> {
  const answers = await Promise.all(
    requestQueries(filters).map((query) => {
      const params = new URLSearchParams({ limit: String(PAGE_SIZE), ...query });
      if (before) params.set("before", before);
      return apiFetch<{ items: AccessLogEntry[]; enabled: boolean }>(`/api/v1/access-logs?${params}`);
    })
  );
  return {
    ...joinPages(
      answers.map((answer) => answer.items),
      PAGE_SIZE
    ),
    enabled: answers[0].enabled
  };
}

/** Puts new entries on top of a list that already reaches further back. */
function refreshed(current: Loaded, page: Loaded): Loaded {
  const known = new Set(current.items.map(entryKey));
  const overlaps = page.items.some((entry) => known.has(entryKey(entry)));
  return overlaps ? { ...current, items: mergeEntries(page.items, current.items) } : page;
}

export function useRequests(filters: RequestFilters, live: boolean) {
  const [data, setData] = useState<Loaded | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const extended = useRef(false);
  const turn = useRef(0);
  const generation = useRef(0);
  const { search, outcome, service, host, ip, countries, operators } = filters;

  const load = useCallback(async () => {
    const mine = ++turn.current;
    try {
      const page = await fetchPage({ search, outcome, service, host, ip, countries, operators });
      if (mine !== turn.current) return;
      setData((current) => (current && extended.current ? refreshed(current, page) : page));
      setError(null);
    } catch (err) {
      if (mine === turn.current) {
        setError(err instanceof ApiError ? err.message : "The requests could not be loaded.");
      }
    }
  }, [search, outcome, service, host, ip, countries, operators]);

  useEffect(() => {
    extended.current = false;
    generation.current += 1;
    void load();
  }, [load]);

  useEffect(() => {
    if (!live) return;
    const timer = window.setInterval(() => {
      if (!document.hidden) void load();
    }, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [live, load]);

  const loadOlder = async () => {
    const last = data?.items[data.items.length - 1];
    if (!last) return;
    const mine = generation.current;
    setLoadingOlder(true);
    try {
      const page = await fetchPage(filters, last.time);
      if (mine !== generation.current) return;
      extended.current = true;
      setData((current) => ({ ...page, items: mergeEntries(current?.items ?? [], page.items) }));
      setError(null);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Older requests could not be loaded.");
    } finally {
      setLoadingOlder(false);
    }
  };

  return { data, error, reload: load, loadOlder, loadingOlder };
}
