import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { SharingPanels } from "@/components/services/sharing-panels";
import type { Service } from "@/lib/types";

const service = { id: 3, name: "Photos", access_mode: "authenticated", access_method: "pin" } as Service;
const link = { id: 4, name: "Party", max_uses: 5, uses: 2, expires_at: null, last_used_at: new Date().toISOString() };
const visit = {
  id: "abc",
  method: "link",
  link_id: 4,
  source_id: null as number | null,
  source_name: "",
  email: "",
  remote_addr: "203.0.113.5",
  user_agent: "Firefox/140",
  country: "DE",
  first_seen_at: new Date().toISOString(),
  last_seen_at: new Date().toISOString(),
  own: false
};

let visits = [visit];
let requests: Array<[method: string, path: string, body: unknown]>;

beforeEach(() => {
  requests = [];
  visits = [visit];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string, init: RequestInit = {}) => {
      const method = init.method ?? "GET";
      requests.push([method, path, init.body ? JSON.parse(String(init.body)) : null]);
      if (method === "DELETE") return new Response(null, { status: 204 });
      if (method === "POST") {
        return new Response(JSON.stringify({ ...link, url: "https://photos.example.com/_portlyn/magic/SECRET?service=3" }), { status: 201 });
      }
      return new Response(JSON.stringify(path.endsWith("/links") ? [link] : visits), { status: 200 });
    })
  );
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, "share");
});

const written = () => requests.filter(([method]) => method !== "GET");

it("ends a link together with everybody who came in with it", async () => {
  render(<SharingPanels service={service} open={false} onClose={() => undefined} />);
  fireEvent.click(await screen.findByRole("button", { name: "End Party now" }));
  const dialog = await screen.findByRole("alertdialog");
  expect(dialog).toHaveTextContent("1 visitor loses access right away.");
  fireEvent.click(within(dialog).getByRole("button", { name: "End now" }));
  await waitFor(() => expect(written()).toEqual([["DELETE", "/api/v1/services/3/links/4", null]]));
});

it("ends a single visit", async () => {
  render(<SharingPanels service={service} open={false} onClose={() => undefined} />);
  fireEvent.click(await screen.findByRole("button", { name: "End the visit of Party, Firefox, 203.0.113.5, Germany" }));
  fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "End" }));
  await waitFor(() => expect(written()).toEqual([["DELETE", "/api/v1/services/3/visits/abc", null]]));
});

it.each([
  ["device", "Block Laptop?", "Block", ["PATCH", "/api/v1/clients/7", { enabled: false }]],
  ["key", "Revoke Laptop?", "Revoke", ["DELETE", "/api/v1/services/3/keys/7", null]],
  ["certificate", "Revoke Laptop?", "Revoke", ["POST", "/api/v1/client-certificates/7/revoke", null]]
])("ends a visit with a %s for good", async (method, title, button, request) => {
  visits = [{ ...visit, method, link_id: 0, source_id: 7, source_name: "Laptop" }];
  render(<SharingPanels service={service} open={false} onClose={() => undefined} />);
  fireEvent.click(await screen.findByRole("button", { name: /^End the visit of Laptop/ }));
  const dialog = await screen.findByRole("alertdialog");
  expect(dialog).toHaveTextContent(title);
  fireEvent.click(within(dialog).getByRole("button", { name: button }));
  await waitFor(() => expect(written()).toEqual([request]));
});

it("tells how often a link was opened", async () => {
  render(<SharingPanels service={service} open={false} onClose={() => undefined} />);
  expect(await screen.findByText(/^Opened 2 of 5 times, last /)).toBeInTheDocument();
});

it("makes a link for one person until tonight and hands it to other apps", async () => {
  const share = vi.fn(async () => undefined);
  Object.defineProperty(navigator, "share", { value: share, configurable: true });
  render(<SharingPanels service={service} open onClose={() => undefined} />);
  fireEvent.change(await screen.findByLabelText("Name"), { target: { value: " Birthday " } });
  fireEvent.click(screen.getByRole("button", { name: "Create link" }));
  expect(await screen.findByAltText("QR code with the link")).toBeInTheDocument();
  const [[, path, body]] = written();
  expect(path).toBe("/api/v1/services/3/links");
  expect(body).toMatchObject({ name: "Birthday", max_uses: 1 });
  expect(new Date((body as { expires_at: string }).expires_at).getHours()).toBe(4);
  fireEvent.click(screen.getByRole("button", { name: "Share" }));
  expect(share).toHaveBeenCalledWith({ title: "Photos", url: "https://photos.example.com/_portlyn/magic/SECRET?service=3" });
});
