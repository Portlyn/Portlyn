import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { Domain } from "@/lib/types";
import { NewServiceForm } from "./new-service-form";

it("creates an SSH service that always asks for an account", () => {
  const onSubmit = vi.fn();
  render(<NewServiceForm id="form" domains={[{ id: 1, name: "example.com" } as Domain]} nodes={[]} groups={[]} onSubmit={onSubmit} />);
  fireEvent.click(screen.getByText("Anyone, without signing in"));
  fireEvent.click(screen.getByRole("button", { name: "SSH" }));
  expect(screen.queryByText("Anyone, without signing in")).toBeNull();
  expect(screen.queryByText("People who know a PIN")).toBeNull();
  expect(screen.queryByLabelText("Path")).toBeNull();

  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Box" } });
  fireEvent.change(screen.getByLabelText("Host"), { target: { value: "192.168.1.20" } });
  fireEvent.submit(document.getElementById("form") as HTMLFormElement);
  expect(onSubmit.mock.calls[0][0]).toMatchObject({
    path: "/",
    target_url: "ssh://192.168.1.20:22",
    access_policy: { access_mode: "authenticated" },
    access_method: "session"
  });
});
