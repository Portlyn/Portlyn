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

function show(start: Container | null) {
  const onSubmit = vi.fn();
  render(
    <>
      <NewServiceForm id="form" domains={[{ id: 1, name: "example.com" } as Domain]} nodes={[]} groups={[]} containers={[jellyfin]} start={start} onSubmit={onSubmit} />
      <button type="submit" form="form">
        Create
      </button>
    </>
  );
  return onSubmit;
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
