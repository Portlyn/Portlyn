"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import type { CountryDatabase } from "@/lib/country-database";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const SETTINGS = "/api/v1/settings/network";
const DATABASE = `${SETTINGS}/country-database`;

/** State of the country database, followed closely while it loads. */
export function useCountryDatabase() {
  const [moving, setMoving] = useState(false);
  const { data, error, reload } = useResource(
    async () => (await apiFetch<{ country_database: CountryDatabase }>(SETTINGS)).country_database,
    "The country database could not be checked.",
    moving ? 2_000 : 30_000
  );
  const { busy, run } = useAction();
  useEffect(() => {
    if (data) setMoving(data.state === "loading" || data.updating);
  }, [data]);

  const act = async (path: string, init: RequestInit, failure: string) => {
    const done = await run(() => apiFetch(path, init), failure);
    await reload();
    return done;
  };
  return {
    database: data,
    error,
    reload,
    busy,
    turn: (on: boolean) =>
      act(SETTINGS, { method: "PATCH", body: JSON.stringify({ country_database_enabled: on }) }, "The setting could not be changed."),
    update: () => act(`${DATABASE}/update`, { method: "POST" }, "The update could not be started."),
    upload: (file: File) =>
      act(`${DATABASE}/upload`, { method: "POST", body: file, headers: { "Content-Type": "application/octet-stream" } }, "The file could not be uploaded."),
    automatic: () => act(`${DATABASE}/upload`, { method: "DELETE" }, "The setting could not be changed.")
  };
}
