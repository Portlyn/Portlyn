"use client";

import { useEffect, useSyncExternalStore } from "react";

import { apiFetch } from "@/lib/api";
import type { Lockdown } from "@/lib/types";

const PATH = "/api/v1/system/lockdown";
const REFRESH_MS = 10_000;

let state: Lockdown | null = null;
const listeners = new Set<() => void>();

function keep(next: Lockdown) {
  state = next;
  for (const listener of listeners) listener();
}

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => void listeners.delete(listener);
};

export async function loadLockdown() {
  keep(await apiFetch<Lockdown>(PATH));
}

export async function setLockdown(active: boolean) {
  keep(await apiFetch<Lockdown>(PATH, { method: "PUT", body: JSON.stringify({ active }) }));
}

/** The same state for the banner and the button. */
export function useLockdown() {
  return useSyncExternalStore(
    subscribe,
    () => state,
    () => null
  );
}

/** Keeps the state fresh, a lockdown can start on another device. */
export function useLockdownRefresh() {
  useEffect(() => {
    const load = () => void loadLockdown().catch(() => undefined);
    load();
    const timer = window.setInterval(() => {
      if (!document.hidden) load();
    }, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, []);
}
