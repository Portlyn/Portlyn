import { describe, expect, it } from "vitest";

import { answerProblem, joinTarget, serviceState, splitTarget, targetProblem } from "@/components/services/service-state";
import type { Service } from "@/lib/types";

const now = Date.parse("2026-12-30T12:00:00Z");
const service = (patch: Partial<Service>) => ({ enabled: true, service_status: "unhealthy", last_deployed_at: "2026-12-30T11:00:00Z", ...patch }) as Service;

describe("service state", () => {
  it("does not raise an alarm while the node has not picked up the service", () => {
    expect(serviceState(service({ node_id: 1, last_deployed_at: "2026-12-30T11:59:30Z" }), now).label).toBe("Waiting for node");
    expect(serviceState(service({ last_deployed_at: "2026-12-30T11:59:30Z" }), now).label).toBe("No answer");
    expect(serviceState(service({ node_id: 1 }), now).tone).toBe("bad");
  });

  it("shows a pause before anything else", () => {
    expect(serviceState(service({ enabled: false }), now).label).toBe("Paused");
  });

  it("tells services without a check apart from failed ones", () => {
    expect(serviceState(service({ service_status: "maintenance" }), now)).toEqual({ tone: "warn", label: "Maintenance" });
    expect(serviceState(service({ service_status: "redirect" }), now)).toEqual({ tone: "ok", label: "Redirect" });
  });

  it("explains failed checks", () => {
    expect(answerProblem('Get "http://10.42.0.2:18103": context deadline exceeded')).toContain("1.5 seconds");
    expect(answerProblem("dial tcp 127.0.0.1:1: connect: connection refused")).toContain("Nothing runs");
    expect(answerProblem("returned status 502")).toContain("502");
    expect(answerProblem("the node has not connected yet")).toContain("node");
  });
});

describe("target", () => {
  it("keeps the kind and port of a terminal", () => {
    expect(splitTarget("ssh://192.168.1.5:2222")).toMatchObject({ scheme: "ssh", host: "192.168.1.5", port: "2222" });
    expect(joinTarget({ scheme: "vnc", host: "desk.lan", port: "", path: "/ignored" })).toBe("vnc://desk.lan:5900");
  });

  it("splits and joins addresses", () => {
    for (const url of ["http://192.168.1.5:8096", "https://nas.lan", "http://[fd00::5]:80/app"]) {
      expect(joinTarget(splitTarget(url))).toBe(url.replace(":80/", ":80/").replace("http://[fd00::5]:80", "http://[fd00::5]"));
    }
    expect(joinTarget({ scheme: "http", host: "nas", port: "81", path: "ui" })).toBe("http://nas:81/ui");
  });

  it("finds wrong input", () => {
    expect(targetProblem({ scheme: "http", host: "http://nas", port: "", path: "" })).toHaveProperty("host");
    expect(targetProblem({ scheme: "http", host: "nas", port: "99999", path: "" })).toHaveProperty("port");
    expect(targetProblem({ scheme: "http", host: "nas", port: "", path: "" })).toEqual({});
  });
});
