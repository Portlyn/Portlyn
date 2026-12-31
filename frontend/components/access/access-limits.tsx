"use client";

import { OperatorField } from "@/components/access/operator-field";
import { useCountryDatabase } from "@/components/access/use-country-database";
import { Button } from "@/components/ui/button";
import { MultiSelect, TagsField } from "@/components/ui/select";
import { Status } from "@/components/ui/status";
import { parseSource, type TagParseResult } from "@/lib/access-rules";
import { apiFetch } from "@/lib/api";
import { countryOptions } from "@/lib/countries";
import { databaseState } from "@/lib/country-database";
import { hasPlaceRules, type Limits } from "@/lib/limits";
import { useResource } from "@/lib/use-resource";
import styles from "./access.module.css";

function parseAddress(raw: string): TagParseResult {
  return raw.trim().startsWith("!") ? { error: `${raw.trim()} is not an IP address or CIDR range` } : parseSource(raw);
}

interface LimitProps {
  limits: Limits;
  onChange: (next: Partial<Limits>) => void;
}

/** The address, country and operator lists that services and ports share. */
export function AccessLimits({ limits, onChange }: LimitProps) {
  const here = useResource(() => apiFetch<{ network?: string }>("/api/v1/geo/lookup"), "").data?.network;
  return (
    <>
      <TagsField
        label="Allowed networks"
        placeholder="Any, or 192.168.1.0/24"
        values={limits.allowedIPs}
        onChange={(allowedIPs) => onChange({ allowedIPs })}
        parse={parseAddress}
        action={
          here && !limits.allowedIPs.includes(here) ? (
            <Button variant="link" className={styles.here} onClick={() => onChange({ allowedIPs: [...limits.allowedIPs, here] })}>
              This network ({here})
            </Button>
          ) : null
        }
      />
      <TagsField
        label="Blocked networks"
        placeholder="None"
        values={limits.blockedIPs}
        onChange={(blockedIPs) => onChange({ blockedIPs })}
        parse={parseAddress}
      />
      <PlaceLimits limits={limits} onChange={onChange} />
    </>
  );
}

/** Countries and operators can only be chosen once the database is there. Without it nobody would get in. */
function PlaceLimits({ limits, onChange }: LimitProps) {
  const { database, error, busy, turn, update } = useCountryDatabase();
  if (!database && !error) return null;

  const usable = !database || database.state === "ready" || database.state === "outdated";
  const state = database && databaseState(database);
  const operators = !database || database.operator_source || limits.blockedOperators.length > 0;
  return (
    <>
      {usable || !database || !state ? null : (
        <div className={styles.database}>
          <div>
            <strong>Countries and network operators</strong>
            {database.state === "off" && hasPlaceRules(limits) ? (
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
      )}
      {usable || hasPlaceRules(limits) ? (
        <>
          <MultiSelect
            label="Allowed countries"
            placeholder="Any"
            options={countryOptions}
            values={limits.allowedCountries}
            onChange={(allowedCountries) => onChange({ allowedCountries })}
          />
          <MultiSelect
            label="Blocked countries"
            placeholder="None"
            options={countryOptions}
            values={limits.blockedCountries}
            onChange={(blockedCountries) => onChange({ blockedCountries })}
          />
          {operators ? (
            <OperatorField
              label="Blocked network operators"
              placeholder="None"
              values={limits.blockedOperators}
              onChange={(blockedOperators) => onChange({ blockedOperators })}
            />
          ) : null}
        </>
      ) : null}
    </>
  );
}
