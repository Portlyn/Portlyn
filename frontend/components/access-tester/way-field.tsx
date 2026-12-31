"use client";

import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type { ServiceKey } from "@/lib/service-keys";
import { useResource } from "@/lib/use-resource";

const LINK = "link";

/** What the explain endpoint has to know about a chosen way in. */
export function wayPayload(way: string) {
  return way === LINK ? { shared_link: true } : way ? { service_key_id: Number(way) } : {};
}

/** What the visitor has instead of an account. */
export function WayField({ serviceID, value, onChange }: { serviceID: number; value: string; onChange: (way: string) => void }) {
  const { data: keys } = useResource(() => apiFetch<ServiceKey[]>(`/api/v1/services/${serviceID}/keys`), "The keys could not be loaded.");
  return (
    <Select
      label="Comes with"
      clearLabel="Nothing"
      placeholder="Nothing"
      options={[{ value: LINK, label: "Shared link" }, ...(keys ?? []).map((key) => ({ value: String(key.id), label: `Key ${key.name}` }))]}
      value={value || null}
      onChange={(way) => onChange(way ?? "")}
    />
  );
}
