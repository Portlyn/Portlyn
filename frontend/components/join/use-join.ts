"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { ApiError, apiFetch } from "@/lib/api";
import { type JoinView, keepGuestKey, readGuestKey, showTicket } from "@/lib/join";

const REFRESH_MS = 10_000;

export function joinError(error: unknown) {
  const code = error instanceof ApiError ? error.code : undefined;
  switch (code) {
    case "link_ended":
      return "This link does not work any more.";
    case "lockdown":
      return "This link does not work right now. Try again later.";
    case "guest_removed":
      return "You were removed from this game.";
    case "link_full":
      return "Too many people joined already.";
    case "rate_limited":
      return "Too many tries. Wait a minute.";
    default:
      return "The server did not answer. Try again.";
  }
}

/** Joins with the token behind the # and keeps the page up to date. */
export function useJoin() {
  const [view, setView] = useState<JoinView | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [checking, setChecking] = useState(false);
  const probed = useRef(false);
  const key = useRef<string | undefined>(undefined);

  const send = useCallback(async (name?: string) => {
    const token = window.location.hash.slice(1);
    key.current ??= readGuestKey(token);
    try {
      const answer = await apiFetch<JoinView>(
        "/api/v1/join",
        { method: "POST", body: JSON.stringify({ token, name, key: key.current }) },
        { auth: false, handleUnauthorized: false }
      );
      if (answer.key) {
        key.current = answer.key;
        keepGuestKey(token, answer.key);
      }
      setView(answer);
      setError(null);
      return answer;
    } catch (err) {
      setError(joinError(err));
      if (err instanceof ApiError && err.status < 429) {
        setView(null);
      }
      return null;
    }
  }, []);

  const load = useCallback(
    async (name?: string) => {
      const answer = await send(name);
      if (!answer?.probe || probed.current) {
        return;
      }
      probed.current = true;
      setChecking(true);
      await showTicket(answer.probe).catch(() => undefined);
      await send();
      setChecking(false);
    },
    [send]
  );

  useEffect(() => {
    void load();
    // Another link in the same tab changes only the part behind the #.
    const reload = () => window.location.reload();
    window.addEventListener("hashchange", reload);
    return () => window.removeEventListener("hashchange", reload);
  }, [load]);

  const joined = view?.joined ?? false;
  useEffect(() => {
    if (!joined) return;
    const timer = window.setInterval(() => {
      if (!document.hidden) void send();
    }, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [joined, send]);

  const join = async (name: string) => {
    setBusy(true);
    const joining = load(name);
    await joining;
    setBusy(false);
  };

  return { view, error, busy, checking, join, retry: () => void load() };
}
