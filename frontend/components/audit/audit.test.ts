import { describe, expect, it } from "vitest";

import { auditTone, describeAction, describeActor, describeSubject, resourceLink } from "@/components/audit/audit-events";
import { auditQuery, noFilters } from "@/components/audit/audit-search";
import type { AuditLog } from "@/lib/types";

const users = new Map([
  [1, "admin@example.test"],
  [2, "lena@example.org"]
]);
const names = { user: users, service: new Map([[4, "Jellyfin"]]) };
const item = (values: Partial<AuditLog>) => ({ id: 1, user_id: 1, resource_id: null, details: "", ...values }) as AuditLog;
const query = (values: Partial<typeof noFilters>) =>
  Object.fromEntries(new URLSearchParams(auditQuery({ ...noFilters, ...values }, users, 0, 50)));

describe("auditQuery", () => {
  it("finds actions by the words shown in the list", () => {
    expect(query({ search: "signed in" }).action_like).toBe("%login%");
    expect(query({ search: "failed sign-in" }).action_like).toBe("%login%fail%");
    expect(query({ search: "Created" }).action_like).toBe("%creat%");
  });

  it("recognises users, status codes and hosts", () => {
    expect(query({ search: "lena@ 403 a.example" })).toMatchObject({ user_id: "2", status_code: "403", host: "a.example" });
    expect(query({ search: "nobody@" }).user_id).toBe("0");
  });

  it("includes the whole last day", () => {
    const { from, to } = query({ from: "2026-12-30", to: "2026-12-30" });
    expect(Number(to) - Number(from)).toBe(86_399);
  });
});

describe("audit entries", () => {
  it("names what happened, to what and by whom", () => {
    const created = item({ action: "create", resource_type: "service", resource_id: 9, details: '{"name":"Immich"}' });
    expect(describeAction(created)).toBe("Created service");
    expect(describeSubject(created, names)).toBe("Immich");
    expect(describeActor(created, names)).toBe("admin@example.test");
    const failed = item({ action: "login_failed", resource_type: "auth", user_id: null, details: '{"email":"root@example.org"}' });
    expect(describeAction(failed)).toBe("Sign-in failed");
    expect(describeActor(failed, names)).toBe("root@example.org");
    expect(auditTone(failed)).toBe("warn");
    expect(describeAction(item({ action: "some_new_thing", resource_type: "service" }))).toBe("Some new thing");
  });

  it("links only to what still exists", () => {
    const update = { action: "update", resource_type: "service" };
    expect(resourceLink(item({ ...update, resource_id: 4 }), names)).toBe("/services/detail?id=4");
    expect(resourceLink(item({ ...update, resource_id: 5 }), names)).toBeNull();
    expect(resourceLink(item({ action: "delete", resource_type: "group", resource_id: 5 }), names)).toBeNull();
    expect(resourceLink(item({ action: "delete", resource_type: "domain", resource_id: 5 }), names)).toBe("/domains");
  });
});
