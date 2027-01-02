"use client";

import { DatabaseSwitch, databaseUsable } from "@/components/access/database-switch";
import { NetworkFields } from "@/components/access/network-fields";
import { OperatorField } from "@/components/access/operator-field";
import { useCountryDatabase } from "@/components/access/use-country-database";
import { MultiSelect } from "@/components/ui/select";
import { countryOptions } from "@/lib/countries";
import { hasPlaceRules, type Limits } from "@/lib/limits";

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
  const country = useCountryDatabase();
  const { database, error } = country;
  if (!database && !error) return null;

  const usable = databaseUsable(country);
  const operators = !database || database.operator_source || limits.blockedOperators.length > 0;
  return (
    <>
      <DatabaseSwitch country={country} needed={hasPlaceRules(limits)} />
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
