"use client";

import { apiFetch } from "@/lib/api";
import type { Container, ContainerList, ContainerServer } from "@/lib/containers";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const nothing: ContainerList = { servers: [], containers: [], services: [] };

export function useContainers() {
  const { data, setData, reload } = useResource(
    () => apiFetch<ContainerList>("/api/v1/containers"),
    "Containers could not be loaded.",
    10_000
  );
  const { busy, run } = useAction();

  const put = (path: string, body: unknown, failure: string) =>
    run(async () => setData(await apiFetch<ContainerList>(path, { method: "PUT", body: JSON.stringify(body) })), failure);

  return {
    list: data ?? nothing,
    busy,
    reload,
    hide: ({ node_id, name }: Container, hidden: boolean) =>
      put("/api/v1/containers/hidden", { node_id, name, hidden }, "The container could not be changed."),
    allowLabels: ({ node_id }: ContainerServer, allowed: boolean) =>
      put("/api/v1/containers/labels", { node_id, allowed }, "The labels could not be changed.")
  };
}

/** The container a service was made from, null when there is none. */
export function useContainerOf(serviceID: number) {
  const { list, reload } = useContainers();
  return { container: list.services.find((item) => item.service_id === serviceID) ?? null, reload };
}
