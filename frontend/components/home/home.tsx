"use client";

import { IconPin, IconPinnedFilled } from "@tabler/icons-react";
import { useState } from "react";

import { AppIcon } from "@/components/ui/app-icon";
import { Empty, LoadingRows } from "@/components/ui/empty";
import { SearchInput } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";
import { appURL, arrange, type MyApp, matching } from "./apps";
import styles from "./home.module.css";

const SEARCH_FROM = 10;

function remember(app: MyApp) {
  void apiFetch(`/api/v1/me/apps/${app.id}/opened`, { method: "POST", keepalive: true }).catch(() => undefined);
}

function AppLink({ app, className }: { app: MyApp; className: string }) {
  return (
    <a className={className} href={appURL(app)} target="_blank" rel="noopener noreferrer" onClick={() => remember(app)}>
      <AppIcon kind={app.kind} hints={[app.name, app.host]} large={className === styles.tile} />
      <span>
        <strong>{app.name}</strong>
        {app.down ? <small className={styles.down}>Not answering</small> : <small>{app.host}</small>}
      </span>
    </a>
  );
}

export function Home() {
  const { data, error, reload, setData } = useResource(() => apiFetch<{ apps: MyApp[] }>("/api/v1/me/apps"), "Your apps could not be loaded.", 60_000);
  const [query, setQuery] = useState("");
  const { run } = useAction();
  const apps = data?.apps ?? [];
  const { top, rest } = query.trim() ? { top: matching(apps, query), rest: [] } : arrange(apps);

  const pin = async (app: MyApp) => {
    const pinned = !app.pinned;
    setData({ apps: apps.map((item) => (item.id === app.id ? { ...item, pinned } : item)) });
    const saved = await run(
      () => apiFetch(`/api/v1/me/apps/${app.id}/pin`, { method: "PUT", body: JSON.stringify({ pinned }) }),
      "The app could not be pinned."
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
        aria-label={app.pinned ? `Unpin ${app.name}` : `Pin ${app.name}`}
        title={app.pinned ? "Unpin" : "Pin"}
        onClick={() => void pin(app)}
      >
        {app.pinned ? <IconPinnedFilled /> : <IconPin />}
      </button>
    </li>
  );

  return (
    <div className={styles.home}>
      <h1 className={styles.hidden}>Your apps</h1>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {apps.length >= SEARCH_FROM ? <SearchInput label="Search" value={query} onChange={setQuery} /> : null}
      {data ? (
        top.length > 0 ? (
          <ul className={styles.top}>{top.map((app) => item(app, styles.tile))}</ul>
        ) : (
          <Empty title={query ? "Nothing found." : "Nothing is shared with you yet."} />
        )
      ) : error ? null : (
        <LoadingRows />
      )}
      {rest.map((section) => (
        <section key={section.label}>
          <h2>{section.label}</h2>
          <ul className={styles.rest}>{section.apps.map((app) => item(app, styles.row))}</ul>
        </section>
      ))}
    </div>
  );
}
