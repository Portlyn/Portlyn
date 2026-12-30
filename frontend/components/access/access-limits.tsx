"use client";

import { MultiSelect, TagsField } from "@/components/ui/select";
import { parseSource, type TagParseResult } from "@/lib/access-rules";
import { countryOptions } from "@/lib/countries";

function parseAddress(raw: string): TagParseResult {
  return raw.trim().startsWith("!") ? { error: `${raw.trim()} is not an IP address or CIDR range` } : parseSource(raw);
}

interface Limits {
  allowedIPs: string[];
  blockedIPs: string[];
  allowedCountries: string[];
  blockedCountries: string[];
}

/** The address and country lists that services and ports share. */
export function AccessLimits({ onChange, ...limits }: Limits & { onChange: (next: Partial<Limits>) => void }) {
  return (
    <>
      <TagsField
        label="Allowed networks"
        placeholder="Any, or 192.168.1.0/24"
        values={limits.allowedIPs}
        onChange={(allowedIPs) => onChange({ allowedIPs })}
        parse={parseAddress}
      />
      <TagsField
        label="Blocked networks"
        placeholder="None"
        values={limits.blockedIPs}
        onChange={(blockedIPs) => onChange({ blockedIPs })}
        parse={parseAddress}
      />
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
    </>
  );
}
