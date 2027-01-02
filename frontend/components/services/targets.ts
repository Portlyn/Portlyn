import type { Tone } from "@/components/ui/status";
import type { Service, ServiceTarget } from "@/lib/types";
import { isWaking, joinTarget, splitTarget, waitsForNode } from "./service-state";
import type { TargetDraft } from "./target-fields";

export function targetsOf(service: Service): ServiceTarget[] {
  return service.targets?.length ? service.targets : [{ id: 0, url: service.target_url, node_id: service.node_id ?? null, mac: "", status: service.service_status ?? "" }];
}

export const addressOf = (target: Pick<ServiceTarget, "url">) => target.url.replace(/^(http|ssh|vnc):\/\//, "").replace(/\/$/, "");

export function targetState(service: Service, target: ServiceTarget, now = Date.now()): { tone: Tone; label: string } {
  if (!service.enabled) return { tone: "off", label: "Paused" };
  if (isWaking(target, now)) return { tone: "wait", label: "Waking up" };
  if (service.service_status === "maintenance" || service.kind === "vnc") return { tone: "off", label: "Not checked" };
  if (target.status === "asleep") return { tone: "off", label: "Asleep" };
  if (target.status === "healthy") {
    const used = service.spread_targets || targetsOf(service).find((item) => item.status === "healthy") === target;
    return used ? { tone: "ok", label: "In use" } : { tone: "ok", label: "Ready" };
  }
  if (target.status !== "unhealthy") return { tone: "wait", label: "Not checked yet" };
  if (target.node_id && waitsForNode(service, now)) return { tone: "wait", label: "Waiting for node" };
  return { tone: "bad", label: "No answer" };
}

export function draftOf(service: Service, target: ServiceTarget | null): TargetDraft {
  return {
    ...splitTarget(target?.url),
    nodeID: target?.node_id ? String(target.node_id) : null,
    mac: target?.mac ?? "",
    passHost: service.pass_host_header,
    skipVerify: service.upstream_skip_verify
  };
}

type Written = Pick<ServiceTarget, "id" | "url" | "node_id" | "mac">;

const written = ({ id, url, node_id, mac }: ServiceTarget): Written => ({ id, url, node_id, mac });

export const listPayload = (targets: ServiceTarget[]) => ({ targets: targets.map(written) });

/** Puts the draft in place of the target, or at the end when there is none yet. */
export function draftPayload(service: Service, target: ServiceTarget | null, draft: TargetDraft) {
  const list = targetsOf(service);
  // A default port that is spelled out stays, a container is known by its address.
  const same = target && joinTarget(draft) === joinTarget(splitTarget(target.url));
  const next: Written = { id: target?.id ?? 0, url: same ? target.url : joinTarget(draft), node_id: draft.nodeID ? Number(draft.nodeID) : null, mac: draft.mac.trim() };
  const known = target ? list.findIndex((item) => item.id === target.id) : -1;
  const position = known < 0 ? list.length : known;
  const others = list.filter((_, index) => index !== position).map(written);
  return {
    targets: [...others.slice(0, position), next, ...others.slice(position)],
    pass_host_header: draft.passHost,
    ...(draft.scheme === "https" || others.length === 0 ? { upstream_skip_verify: draft.scheme === "https" && draft.skipVerify } : {})
  };
}

export function moved(targets: ServiceTarget[], from: number, to: number) {
  const next = [...targets];
  next.splice(to, 0, ...next.splice(from, 1));
  return next;
}
