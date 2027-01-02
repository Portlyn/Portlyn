import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { KeysPanel } from "@/components/services/keys-panel";
import type { ServiceKey } from "@/lib/service-keys";
import type { Service } from "@/lib/types";

const api = vi.hoisted(() => ({ fetch: vi.fn() }));
vi.mock("@/lib/api", () => ({ apiFetch: api.fetch }));

const photos = { id: 7, name: "Photos", hostname: "immich.example.com", path: "/", access_mode: "authenticated", access_rules: [] } as unknown as Service;
const phone = { id: 3, name: "Phone", prefix: "plyk_00112233", status: "active", paths: [], methods: [], in_address: false } as unknown as ServiceKey;
let keys: ServiceKey[] = [];

beforeEach(() => {
  keys = [];
  api.fetch.mockReset().mockImplementation(async (_path: string, init?: RequestInit) => {
    if (init?.method !== "POST") return keys;
    return { ...phone, key: "plyk_00112233_secret" };
  });
});
afterEach(cleanup);

it("shows a new key once with lines to copy", async () => {
  render(<KeysPanel service={photos} busy={false} onRules={() => undefined} />);
  fireEvent.click(await screen.findByRole("button", { name: "New key" }));
  fireEvent.click(await screen.findByRole("button", { name: "Create" }));
  expect(await screen.findByText("Enter a name")).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Phone" } });
  fireEvent.click(screen.getByRole("radio", { name: "Only read" }));
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  expect(await screen.findByText("plyk_00112233_secret")).toBeInTheDocument();
  expect(screen.getByText('curl -H "X-Portlyn-Key: plyk_00112233_secret" "http://immich.example.com/"')).toBeInTheDocument();
  const [path, init] = api.fetch.mock.calls.find(([, options]) => options?.method === "POST") ?? [];
  expect(path).toBe("/api/v1/services/7/keys");
  expect(JSON.parse(init.body)).toMatchObject({ name: "Phone", paths: [], in_address: false, methods: expect.arrayContaining(["GET"]) });
});

it("lets the mobile app of a known service in, after the rules that exist", async () => {
  const onRules = vi.fn();
  const rule = { name: "", action: "deny" as const, sources: [], paths: ["/x"] };
  const { rerender } = render(<KeysPanel service={{ ...photos, access_rules: [rule] }} busy={false} onRules={onRules} />);
  fireEvent.click(await screen.findByRole("button", { name: "Let the mobile app in" }));
  expect(onRules).not.toHaveBeenCalled();
  fireEvent.click(await screen.findByRole("button", { name: "Let in" }));
  const [rules] = onRules.mock.calls[0];
  expect(rules.map((item: { action: string }) => item.action)).toEqual(["deny", "authenticate", "allow"]);
  rerender(<KeysPanel service={{ ...photos, access_rules: rules }} busy={false} onRules={onRules} />);
  expect(screen.queryByRole("button", { name: "Let the mobile app in" })).toBeNull();
});

it("stays away from services that are open anyway, unless keys exist", async () => {
  const open = { ...photos, access_mode: "public" } as Service;
  const { container, unmount } = render(<KeysPanel service={open} busy={false} onRules={() => undefined} />);
  await waitFor(() => expect(api.fetch).toHaveBeenCalled());
  expect(container).toBeEmptyDOMElement();
  unmount();
  keys = [phone];
  render(<KeysPanel service={open} busy={false} onRules={() => undefined} />);
  expect(await screen.findByText("Phone")).toBeInTheDocument();
});
