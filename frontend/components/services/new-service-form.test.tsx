import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { NewServiceForm } from "@/components/services/new-service-form";
import type { Domain } from "@/lib/types";

afterEach(cleanup);

const domains = [{ id: 1, name: "example.com" }] as Domain[];

async function choose(app: string) {
  fireEvent.click(screen.getByRole("combobox", { name: "App" }));
  const option = await screen.findByRole("option", { name: app });
  fireEvent.pointerDown(option);
  fireEvent.click(option);
}

it("opens the paths of a mobile app only when asked to", async () => {
  const onSubmit = vi.fn();
  const { container } = render(<NewServiceForm id="form" domains={domains} nodes={[]} groups={[]} onSubmit={onSubmit} />);
  const submit = () => fireEvent.submit(container.querySelector("form") as HTMLFormElement);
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
