import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { NewServiceForm } from "@/components/services/new-service-form";
import type { Container } from "@/lib/containers";
import type { Domain } from "@/lib/types";

afterEach(cleanup);

const jellyfin: Container = {
  name: "media-jellyfin-1",
  image: "jellyfin/jellyfin",
  ports: [{ protocol: "tcp", host: "127.0.0.1", port: 18096, container_port: 8096 }],
  node_id: null,
  hidden: false,
  wants_service: false,
  service_id: null,
  problem: ""
};

const nextcloud: Container = {
  ...jellyfin,
  name: "nextcloud",
  image: "nextcloud:33",
  ports: [{ protocol: "tcp", host: "127.0.0.1", port: 8080, container_port: 80 }]
};
const metrics: Container = {
  ...jellyfin,
  name: "metrics",
  image: "xperimental/nextcloud-exporter",
  ports: [{ protocol: "tcp", host: "127.0.0.1", port: 9205, container_port: 9205 }]
};

function show(start: Container | null) {
  const onSubmit = vi.fn();
  render(
    <>
      <NewServiceForm id="form" domains={[{ id: 1, name: "example.com" } as Domain]} nodes={[]} groups={[]} containers={[jellyfin, nextcloud, metrics]} start={start} onSubmit={onSubmit} />
      <button type="submit" form="form">
        Create
      </button>
    </>
  );
  return onSubmit;
}

async function choose(app: string) {
  fireEvent.click(screen.getByRole("combobox", { name: "App" }));
  const option = await screen.findByRole("option", { name: app });
  fireEvent.pointerDown(option);
  fireEvent.click(option);
}

it("is filled in for a found container and keeps it as the target", () => {
  const onSubmit = show(jellyfin);
  fireEvent.click(screen.getByText("Create"));
  expect(onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({
      name: "Jellyfin",
      subdomain: "jellyfin",
      domain_id: 1,
      target_url: "http://127.0.0.1:18096",
      auth_policy: "authenticated",
      container: { name: "media-jellyfin-1", port: 8096 }
    })
  );
});

it("lets go of the container when the target is changed by hand", () => {
  const onSubmit = show(jellyfin);
  fireEvent.change(screen.getByLabelText("Host"), { target: { value: "192.168.1.9" } });
  fireEvent.click(screen.getByText("Create"));
  expect(onSubmit.mock.calls[0][0]).toMatchObject({ target_url: "http://192.168.1.9:18096" });
  expect(onSubmit.mock.calls[0][0]).not.toHaveProperty("container");
});

it("leaves containers and targets out of a redirect", () => {
  const onSubmit = show(jellyfin);
  fireEvent.click(screen.getByText("Redirect"));
  expect(screen.queryByLabelText("Container")).toBeNull();
  expect(screen.queryByLabelText("Host")).toBeNull();
  fireEvent.change(screen.getByLabelText("Send visitors to"), { target: { value: "new.example.net" } });
  fireEvent.click(screen.getByText("Create"));
  expect(onSubmit.mock.calls[0][0]).toMatchObject({ target_url: "https://new.example.net", delivery: { redirect: { keep_path: true } } });
  expect(onSubmit.mock.calls[0][0]).not.toHaveProperty("container");
});

it("asks for an account unless the app itself is known to do so", () => {
  const known = show(nextcloud);
  fireEvent.click(screen.getByText("Create"));
  expect(known.mock.calls[0][0]).toMatchObject({ auth_policy: "public" });
  cleanup();

  const helper = show(metrics);
  fireEvent.click(screen.getByText("Create"));
  expect(helper.mock.calls[0][0]).toMatchObject({ auth_policy: "authenticated" });
});

it("does not keep public access for the next container", async () => {
  const onSubmit = show(nextcloud);
  fireEvent.click(screen.getByLabelText("Container"));
  const option = await screen.findByRole("option", { name: /metrics/ });
  fireEvent.mouseMove(option);
  fireEvent.pointerDown(option);
  fireEvent.click(option);
  fireEvent.click(screen.getByText("Create"));
  expect(onSubmit.mock.calls[0][0]).toMatchObject({ target_url: "http://127.0.0.1:9205", auth_policy: "authenticated" });
});

it("creates an SSH service that always asks for an account", () => {
  const onSubmit = show(nextcloud);
  fireEvent.click(screen.getByRole("button", { name: "SSH" }));
  for (const label of ["Container", "App", "Path", "Accept any certificate"]) expect(screen.queryByLabelText(label)).toBeNull();
  for (const text of ["Anyone, without signing in", "People who know a PIN", "HTTPS"]) expect(screen.queryByText(text)).toBeNull();

  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Box" } });
  fireEvent.change(screen.getByLabelText("Host"), { target: { value: "192.168.1.20" } });
  fireEvent.click(screen.getByText("Create"));
  expect(onSubmit.mock.calls[0][0]).toMatchObject({
    path: "/",
    target_url: "ssh://192.168.1.20:22",
    access_policy: { access_mode: "restricted", allowed_roles: ["admin"] },
    access_method: "session"
  });
  expect(onSubmit.mock.calls[0][0]).not.toHaveProperty("container");
});

it("opens the paths of a mobile app only when asked to", async () => {
  const onSubmit = show(null);
  const submit = () => fireEvent.click(screen.getByText("Create"));
  expect(screen.queryByRole("switch", { name: "Let the mobile app in" })).toBeNull();

  await choose("Jellyfin");
  fireEvent.change(screen.getByLabelText("Host"), { target: { value: "127.0.0.1" } });
  submit();
  expect(onSubmit.mock.lastCall?.[0]).not.toHaveProperty("access_rules");

  fireEvent.click(screen.getByRole("switch", { name: "Let the mobile app in" }));
  submit();
  const rules = onSubmit.mock.lastCall?.[0].access_rules;
  expect(rules.map((rule: { action: string }) => rule.action)).toEqual(["authenticate", "authenticate", "authenticate", "allow"]);
  expect(rules[3].paths).toContain("/Items");

  await choose("Nextcloud");
  expect(screen.queryByRole("switch", { name: "Let the mobile app in" })).toBeNull();
  fireEvent.click(screen.getByRole("radio", { name: "Everyone with an account" }));
  expect(screen.getByRole("switch", { name: "Let the mobile app in" })).not.toBeChecked();
});

it("asks again about the mobile app after another container was chosen", () => {
  const onSubmit = show(jellyfin);
  fireEvent.click(screen.getByRole("switch", { name: "Let the mobile app in" }));
  fireEvent.click(screen.getByRole("button", { name: "SSH" }));
  expect(screen.queryByRole("switch", { name: "Let the mobile app in" })).toBeNull();
  fireEvent.change(screen.getByLabelText("Host"), { target: { value: "192.168.1.20" } });
  fireEvent.click(screen.getByText("Create"));
  expect(onSubmit.mock.calls[0][0]).toMatchObject({ target_url: "ssh://192.168.1.20:22" });
  expect(onSubmit.mock.calls[0][0]).not.toHaveProperty("access_rules");
});
