import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { RefusedAddresses } from "@/components/traffic/refused-addresses";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("asks before it blocks something of the own network", async () => {
  const sent: unknown[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_path: string, init: RequestInit = {}) => {
      if (init.method !== "POST") {
        const item = { address: "198.18.1.9", count: 3, last: new Date().toISOString(), service_name: "Photos", blocked: false, in_tunnel: false };
        return new Response(JSON.stringify({ items: [item], enabled: true }), { status: 200 });
      }
      const body = JSON.parse(String(init.body));
      sent.push(body);
      return body.own
        ? new Response("{}", { status: 200 })
        : new Response(JSON.stringify({ error: { code: "own_network", message: "198.18.1.9 belongs to the node nas" } }), { status: 409 });
    })
  );
  render(<RefusedAddresses period="1" />);
  fireEvent.click(await screen.findByRole("button", { name: "Block this address" }));
  const dialog = await screen.findByRole("alertdialog");
  expect(dialog).toHaveTextContent("198.18.1.9 belongs to the node nas.");
  fireEvent.click(within(dialog).getByRole("button", { name: "Block" }));
  await waitFor(() => expect(sent).toEqual([{ address: "198.18.1.9", own: false }, { address: "198.18.1.9", own: true }]));
});
