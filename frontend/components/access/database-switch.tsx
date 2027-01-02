"use client";

import type { useCountryDatabase } from "@/components/access/use-country-database";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { databaseState } from "@/lib/country-database";
import styles from "./access.module.css";

type Database = ReturnType<typeof useCountryDatabase>;

export function databaseUsable({ database }: Pick<Database, "database">) {
  return !database || database.state === "ready" || database.state === "outdated";
}

/** Turns the country database on where countries are chosen. Empty as soon as it can be used. */
export function DatabaseSwitch({ country, needed }: { country: Database; needed: boolean }) {
  const { database, busy, turn, update } = country;
  if (!database || databaseUsable(country)) return null;
  const state = databaseState(database);
  return (
    <div className={styles.database}>
      <div>
        <strong>Countries and network operators</strong>
        {database.state === "off" && needed ? (
          <Status tone="bad">Off, nobody gets in from the internet</Status>
        ) : (
          <Status tone={state.tone}>{state.text}</Status>
        )}
      </div>
      {database.state === "off" ? (
        <Button busy={busy} onClick={() => void turn(true)}>
          Turn on
        </Button>
      ) : null}
      {database.state === "failed" && database.automatic ? (
        <Button busy={busy} onClick={() => void update()}>
          Try again
        </Button>
      ) : null}
    </div>
  );
}
