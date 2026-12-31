"use client";

import { IconPin, IconPinnedFilled } from "@tabler/icons-react";
import { type KeyboardEvent, useCallback, useRef, useState } from "react";

import { useSearchShortcut } from "@/components/shell/search";
import { AppIcon } from "@/components/ui/app-icon";
import { Empty, LoadingRows } from "@/components/ui/empty";
import { SearchInput } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";
import { useT } from "@/lib/language";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";
import { appURL, arrange, type MyApp, matching, noteOf } from "./apps";
import { GameServers } from "./game-servers";
import styles from "./home.module.css";
import { matchingServers, type MyServer } from "./servers";

const SEARCH_FROM = 10;

function remember(app: MyApp) {
  void apiFetch(`/api/v1/me/apps/${app.id}/opened`, { method: "POST", keepalive: true }).catch(() => undefined);
}

function AppLink({ app, className }: { app: MyApp; className: string }) {
  const note = noteOf(app);
  return (
    <a className={className} href={appURL(app)} target="_blank" rel="noopener noreferrer" onClick={() => remember(app)}>
      <AppIcon kind={app.kind} hints={[app.name, app.host]} large={className === styles.tile} />
      <span>
        <strong>{app.name}</strong>
        <small className={note.wrong ? styles.down : undefined}>{note.text}</small>
      </span>
    </a>
  );
}

export function Home() {
  const t = useT();
  const { data, error, reload, setData } = useResource(() => apiFetch<{ apps: MyApp[] }>("/api/v1/me/apps"), t("home.loadFailed"), 60_000);
  const games = useResource(() => apiFetch<{ ports: MyServer[] }>("/api/v1/me/ports"), t("home.loadFailed"), 30_000);
  const [query, setQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const page = useRef<HTMLDivElement>(null);
  const { run } = useAction();
  const apps = data?.apps ?? [];
  const all = games.data?.ports ?? [];
  const servers = matchingServers(all, query);
  const { top, rest } = query.trim() ? { top: matching(apps, query), rest: [] } : arrange(apps);
  const problem = error ?? games.error;

  const search = useCallback(() => {
    setSearching(true);
    page.current?.querySelector("input")?.focus();
  }, []);
  useSearchShortcut(search, true);

  const onSearchKey = (event: KeyboardEvent) => {
    if (event.key === "Enter" && query.trim()) {
      page.current?.querySelector<HTMLElement>("li :is(a, button)")?.click();
    } else if (event.key === "Escape") {
      setQuery("");
      setSearching(false);
      (event.target as HTMLElement).blur();
    }
  };

  const pin = async (app: MyApp) => {
    const pinned = !app.pinned;
    setData({ apps: apps.map((item) => (item.id === app.id ? { ...item, pinned } : item)) });
    const saved = await run(
      () => apiFetch(`/api/v1/me/apps/${app.id}/pin`, { method: "PUT", body: JSON.stringify({ pinned }) }),
      t("home.pinFailed")
    );
    if (!saved) await reload();
  };

  const item = (app: MyApp, className: string) => (
    <li key={app.id}>
      <AppLink app={app} className={className} />
      <button
        type="button"
        className={styles.pin}
        aria-pressed={app.pinned}
        aria-label={t(app.pinned ? "home.unpinApp" : "home.pinApp", { app: app.name })}
        title={t(app.pinned ? "home.unpin" : "home.pin")}
        onClick={() => void pin(app)}
      >
        {app.pinned ? <IconPinnedFilled /> : <IconPin />}
      </button>
    </li>
  );

  return (
    <div className={styles.home} ref={page}>
      <h1 className={styles.hidden}>{t("home.title")}</h1>
      {problem ? <LoadError message={problem} onRetry={() => void Promise.all([reload(), games.reload()])} /> : null}
      <div className={searching || apps.length + all.length >= SEARCH_FROM ? undefined : styles.hidden} onKeyDown={onSearchKey} onFocus={() => setSearching(true)}>
        <SearchInput value={query} onChange={setQuery} />
      </div>
      {data ? top.length > 0 ? <ul className={styles.top}>{top.map((app) => item(app, styles.tile))}</ul> : null : error ? null : <LoadingRows />}
      {data && games.data && top.length + servers.length === 0 ? <Empty title={query ? t("home.noMatch") : t("home.empty")} /> : null}
      {servers.length > 0 ? <GameServers servers={servers} reload={games.reload} /> : null}
      {rest.map((section) => (
        <section key={section.label}>
          <h2>{section.label}</h2>
          <ul className={styles.rest}>{section.apps.map((app) => item(app, styles.row))}</ul>
        </section>
      ))}
    </div>
  );
}
