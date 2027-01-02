"use client";

import { useMemo } from "react";

import { useOperatorNames } from "@/components/access/operator-field";
import { apiFetch } from "@/lib/api";
import type { PlaceNames } from "@/lib/places";
import type { NamedNetwork } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

const loadNetworks = () => apiFetch<NamedNetwork[]>("/api/v1/networks");

/** The network that the hub sees this browser in. */
export function useOwnNetwork() {
  return useResource(() => apiFetch<{ network?: string }>("/api/v1/geo/lookup"), "").data?.network;
}

export interface KnownPlaces {
  networks: NamedNetwork[];
  own?: string;
  names: PlaceNames;
}

/** Names for everything that lists and rules refer to by number. */
export function usePlaceNames(operators: number[] = []): PlaceNames & { all: NamedNetwork[] } {
  const all = useResource(loadNetworks, "").data;
  const known = useOperatorNames(operators);
  return useMemo(
    () => ({ all: all ?? [], networks: new Map((all ?? []).map((network) => [network.id, network.name])), operators: known }),
    [all, known]
  );
}

export function useKnownPlaces(operators: number[] = []): KnownPlaces {
  const names = usePlaceNames(operators);
  return { networks: names.all, own: useOwnNetwork(), names };
}
