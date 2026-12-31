import { describe, expect, it } from "vitest";

import { draftOf, draftPayload, listPayload, moved, targetState, targetsOf } from "@/components/services/targets";
import type { Service, ServiceTarget } from "@/lib/types";

const now = Date.parse("2026-12-31T12:00:00Z");
const target = (id: number, patch: Partial<ServiceTarget> = {}): ServiceTarget => ({ id, url: `http://10.0.0.${id}:80`, node_id: null, mac: "", status: "healthy", ...patch });
const service = (targets: ServiceTarget[], patch: Partial<Service> = {}) =>
  ({ enabled: true, target_url: "http://10.0.0.1:80", last_deployed_at: "2026-12-31T11:00:00Z", targets, ...patch }) as Service;

describe("targets", () => {
  it("shows which target is used", () => {
    const item = service([target(1, { status: "unhealthy" }), target(2), target(3)]);
    expect(targetsOf(item).map((entry) => targetState(item, entry, now).label)).toEqual(["No answer", "In use", "Ready"]);
    item.spread_targets = true;
    expect(targetsOf(item).map((entry) => targetState(item, entry, now).label)).toEqual(["No answer", "In use", "In use"]);
  });

  it("tells sleeping machines from broken ones", () => {
    const asleep = target(1, { status: "asleep", mac: "00:11:22:33:44:55" });
    expect(targetState(service([asleep]), asleep, now)).toEqual({ tone: "off", label: "Asleep" });
    expect(targetState(service([asleep]), { ...asleep, woken_at: "2026-12-31T11:58:00Z" }, now).label).toBe("Waking up");
    expect(targetState(service([asleep]), { ...asleep, woken_at: "2026-12-31T11:50:00Z" }, now).label).toBe("Asleep");
    const fresh = target(2, { status: "unhealthy", node_id: 4 });
    expect(targetState(service([fresh], { last_deployed_at: "2026-12-31T11:59:30Z" }), fresh, now).label).toBe("Waiting for node");
  });

  it("changes one target and leaves the others alone", () => {
    const list = [target(1), target(2, { node_id: 4, mac: "00:11:22:33:44:55" }), target(3)];
    const item = service(list, { upstream_skip_verify: true, pass_host_header: false });
    const seenEarlier = { ...list[1] };
    const changed = draftPayload(item, seenEarlier, { ...draftOf(item, list[1]), port: "81" });
    expect(changed.targets.map((entry) => entry.url)).toEqual(["http://10.0.0.1:80", "http://10.0.0.2:81", "http://10.0.0.3:80"]);
    expect(changed.targets[1]).toEqual({ id: 2, url: "http://10.0.0.2:81", node_id: 4, mac: "00:11:22:33:44:55" });
    expect(changed).not.toHaveProperty("upstream_skip_verify");
    expect(draftPayload(item, list[0], { ...draftOf(item, list[0]), passHost: true }).targets[0].url).toBe("http://10.0.0.1:80");
    const added = draftPayload(item, null, { ...draftOf(item, null), host: "10.0.0.9" });
    expect(added.targets.map((entry) => entry.id)).toEqual([1, 2, 3, 0]);
    expect(listPayload(moved(list, 2, 0)).targets.map((entry) => entry.id)).toEqual([3, 1, 2]);
  });

  it("knows services from hubs without a list", () => {
    const old = { ...service([]), targets: undefined, node_id: 4, service_status: "healthy" } as Service;
    expect(targetsOf(old)).toMatchObject([{ id: 0, url: "http://10.0.0.1:80", node_id: 4, status: "healthy" }]);
  });
});
