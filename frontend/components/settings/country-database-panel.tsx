"use client";

import { useRef, useState } from "react";

import { DatabaseCredit } from "@/components/access/place-value";
import { useCountryDatabase } from "@/components/access/use-country-database";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { Switch } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { Facts, Panel, PanelBody, PanelFoot, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { databaseState, needsCredit, problemText } from "@/lib/country-database";
import { formatRelative } from "@/lib/format";
import styles from "./settings.module.css";

export function CountryDatabasePanel() {
  const { database, error, reload, busy, turn, update, upload, automatic } = useCountryDatabase();
  const [asking, setAsking] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  if (!database) {
    return error ? (
      <LoadError message={error} onRetry={reload} />
    ) : (
      <Panel>
        <LoadingRows rows={2} />
      </Panel>
    );
  }

  const state = databaseState(database);
  const failed = database.state !== "failed" && problemText(database);
  return (
    <Panel>
      <PanelHead title="Countries and network operators" />
      <PanelBody>
        <Switch
          label="Look up country and network operator"
          checked={database.enabled}
          disabled={busy}
          onChange={(on) => {
            if (!on && database.used_by > 0) setAsking(true);
            else void turn(on);
          }}
        />
      </PanelBody>
      <Facts
        items={[
          [
            "Database",
            <Status key="state" tone={state.tone}>
              {state.text}
            </Status>
          ],
          Boolean(failed) && ["Last check", `${formatRelative(database.checked_at, "Failed")}, ${failed}`],
          needsCredit(database) && ["Source", <DatabaseCredit key="credit" />]
        ]}
      />
      <PanelFoot>
        <span />
        <div className={styles.actions}>
          <Button disabled={busy} onClick={() => picker.current?.click()}>
            Upload file
          </Button>
          <input
            ref={picker}
            type="file"
            accept=".mmdb,.gz"
            hidden
            onChange={(event) => {
              const file = event.currentTarget.files?.[0];
              event.currentTarget.value = "";
              if (file) void upload(file);
            }}
          />
          {database.automatic ? (
            <Button busy={busy || database.updating} onClick={() => void update()}>
              Update now
            </Button>
          ) : database.enabled ? (
            <Button busy={busy} onClick={() => void automatic()}>
              Use automatic updates
            </Button>
          ) : null}
        </div>
      </PanelFoot>
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        onConfirm={() => {
          setAsking(false);
          void turn(false);
        }}
        title="Turn off country lookup?"
        confirmLabel="Turn off"
      >
        <p>
          {database.used_by === 1 ? "One service or port has" : `${database.used_by} services and ports have`} rules for countries or operators. Nobody
          gets in there from the internet while this is off.
        </p>
      </ConfirmDialog>
    </Panel>
  );
}
