"use client";

import { NetworkFields } from "@/components/access/network-fields";
import { OperatorField } from "@/components/access/operator-field";
import { useCountryDatabase } from "@/components/access/use-country-database";
import { Button } from "@/components/ui/button";
import { MultiSelect } from "@/components/ui/select";
import { Status } from "@/components/ui/status";
import { countryOptions } from "@/lib/countries";
import { databaseState } from "@/lib/country-database";
import { hasPlaceRules, type Limits } from "@/lib/limits";
import styles from "./access.module.css";

interface LimitProps {
  limits: Limits;
  onChange: (next: Partial<Limits>) => void;
}

/** The address, country and operator lists that services and ports share. */
export function AccessLimits({ limits, onChange }: LimitProps) {
  return (
    <>
      <NetworkFields
        allowed={limits.allowedIPs}
        blocked={limits.blockedIPs}
        onAllowed={(allowedIPs) => onChange({ allowedIPs })}
        onBlocked={(blockedIPs) => onChange({ blockedIPs })}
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
