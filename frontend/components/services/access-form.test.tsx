import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { AccessForm } from "@/components/services/access-form";
import { inheritedGroup } from "@/lib/service-access";
import type { Service, ServiceGroup } from "@/lib/types";

const group = (id: number, name: string) =>
  ({ id, name, default_access_policy: { access_mode: "authenticated", allowed_roles: [], allowed_groups: [], allowed_service_groups: [] } }) as unknown as ServiceGroup;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("lets a service use the access of any service group", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string) => new Response(JSON.stringify(path.endsWith("/service-groups") ? [group(4, "Family"), group(6, "Work")] : path.endsWith("/networks") ? [] : {})))
  );
  const service = { id: 1, name: "Photos", access_mode: "authenticated", ip_allowlist: [], ip_blocklist: [], service_groups: [] } as unknown as Service;
  const onSubmit = vi.fn();
  await act(async () => {
    render(
      <>
        <AccessForm id="form" service={service} groups={[]} onSubmit={onSubmit} />
        <button type="submit" form="form">
          Save
        </button>
      </>
    );
  });
  await act(async () => void fireEvent.click(screen.getByRole("radio", { name: "As set in a service group" })));
  await act(async () => void fireEvent.click(screen.getByRole("switch", { name: "Stays open during a lockdown" })));
  await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Save" })));
  expect(onSubmit).toHaveBeenCalledOnce();
  expect(onSubmit.mock.calls[0][0]).toMatchObject({ use_group_policy: true, service_group_ids: [4], stays_open: true });
});

it("keeps the other service groups of a service", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string) => new Response(JSON.stringify(path.endsWith("/service-groups") ? [group(4, "Family"), group(6, "Work")] : path.endsWith("/networks") ? [] : {})))
  );
  const service = {
    id: 1,
    name: "Photos",
    use_group_policy: true,
    access_mode: "authenticated",
    ip_allowlist: [],
    ip_blocklist: [],
    service_groups: [group(6, "Work"), group(4, "Family")]
  } as unknown as Service;
  const onSubmit = vi.fn();
  await act(async () => {
    render(
      <>
        <AccessForm id="form" service={service} groups={[]} onSubmit={onSubmit} />
        <button type="submit" form="form">
          Save
        </button>
      </>
    );
  });
  await act(async () => void fireEvent.click(screen.getByRole("switch", { name: "Stays open during a lockdown" })));
  await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Save" })));
  expect(onSubmit.mock.calls[0][0]).toMatchObject({ use_group_policy: true, service_group_ids: [4, 6] });
});

it("takes the first service group with an access of its own", () => {
  const service = { use_group_policy: true, service_groups: [group(6, "Work"), group(4, "Family")] } as unknown as Service;
  expect(inheritedGroup(service)?.name).toBe("Family");
  expect(inheritedGroup({ ...service, use_group_policy: false })).toBeUndefined();
});
