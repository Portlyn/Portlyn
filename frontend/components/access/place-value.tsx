"use client";

import { ExternalButton } from "@/components/ui/button";
import { apiFetch } from "@/lib/api";
import { type Place, placeText } from "@/lib/limits";
import { useResource } from "@/lib/use-resource";
import styles from "./access.module.css";

export function DatabaseCredit() {
  return (
    <ExternalButton variant="link" href="https://db-ip.com">
      IP Geolocation by DB-IP
    </ExternalButton>
  );
}

/** Country and operator of an address, with the link that the licence of DB-IP asks for. */
export function PlaceValue({ place }: { place: Place }) {
  const { data } = useResource(() => apiFetch<{ credit?: string }>("/api/v1/geo/lookup"), "");
  return (
    <span className={styles.place}>
      {placeText(place)}
      {data?.credit === "db-ip" ? <DatabaseCredit /> : null}
    </span>
  );
}
