"use client";

import { PlacesField } from "@/components/access/places-field";
import { useKnownPlaces } from "@/components/access/use-known-places";
import { Button } from "@/components/ui/button";
import styles from "./access.module.css";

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
  const known = useKnownPlaces();
  return (
    <>
      <PlacesField
        label="Allowed networks"
        placeholder="Any, or 192.168.1.0/24"
        values={allowed}
        onChange={onAllowed}
        known={known}
        action={<OwnNetwork network={known.own} values={allowed} onChange={onAllowed} />}
      />
      <PlacesField label="Blocked networks" placeholder="None" values={blocked} onChange={onBlocked} known={known} />
    </>
  );
}
