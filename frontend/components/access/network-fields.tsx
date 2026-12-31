"use client";

import { Button } from "@/components/ui/button";
import { TagsField } from "@/components/ui/select";
import { parseSource, type TagParseResult } from "@/lib/access-rules";
import { apiFetch } from "@/lib/api";
import { useResource } from "@/lib/use-resource";
import styles from "./access.module.css";

function parseAddress(raw: string): TagParseResult {
  return raw.trim().startsWith("!") ? { error: `${raw.trim()} is not an IP address or CIDR range` } : parseSource(raw);
}

/** The network that the hub sees this browser in. */
export function useOwnNetwork() {
  return useResource(() => apiFetch<{ network?: string }>("/api/v1/geo/lookup"), "").data?.network;
}

/** Adds the own network to a list, for the label row of its field. */
export function OwnNetwork({ network, values, onChange }: { network?: string; values: string[]; onChange: (values: string[]) => void }) {
  if (!network || values.includes(network)) return null;
  return (
    <Button variant="link" className={styles.here} onClick={() => onChange([...values, network])}>
      This network ({network})
    </Button>
  );
}

export function NetworkFields({
  allowed,
  blocked,
  onAllowed,
  onBlocked
}: {
  allowed: string[];
  blocked: string[];
  onAllowed: (values: string[]) => void;
  onBlocked: (values: string[]) => void;
}) {
  const network = useOwnNetwork();
  return (
    <>
      <TagsField
        label="Allowed networks"
        placeholder="Any, or 192.168.1.0/24"
        values={allowed}
        onChange={onAllowed}
        parse={parseAddress}
        action={<OwnNetwork network={network} values={allowed} onChange={onAllowed} />}
      />
      <TagsField label="Blocked networks" placeholder="None" values={blocked} onChange={onBlocked} parse={parseAddress} />
    </>
  );
}
