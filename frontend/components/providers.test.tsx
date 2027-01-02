import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Providers, useAuth } from "@/components/providers";
import { apiFetch } from "@/lib/api";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));
const place = vi.hoisted(() => ({ pathname: "/" }));

vi.mock("next/navigation", () => ({ useRouter: () => router, usePathname: () => place.pathname }));

function Who() {
  const { user, logout } = useAuth();
  return (
    <button type="button" onClick={() => void logout()}>
      {user?.email ?? "nobody"}
    </button>
  );
}

let signedIn: boolean;

function open(address: string) {
  window.history.replaceState(null, "", address);
  place.pathname = window.location.pathname;
  render(
    <Providers>
      <Who />
    </Providers>
  );
}

beforeEach(() => {
  signedIn = true;
  globalThis.fetch = vi.fn().mockImplementation(async () =>
    signedIn
      ? new Response(JSON.stringify({ email: "lena@example.com", role: "viewer" }))
      : new Response(JSON.stringify({ error: { code: "unauthorized", message: "missing or invalid session" } }), { status: 401 })
  );
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState(null, "", "/");
});

it("comes back to the same page after the session is over", async () => {
  open("/domains?domain=3");
  await screen.findByText("lena@example.com");
  signedIn = false;
  await apiFetch("/api/v1/domains").catch(() => undefined);
  expect(router.replace).toHaveBeenCalledWith("/login?next=%2Fdomains%3Fdomain%3D3");
});

it("stays on the sign-in page of a service when the session is over", async () => {
  open("/route-login?serviceId=3");
  await screen.findByText("lena@example.com");
  signedIn = false;
  await apiFetch("/api/v1/route-auth/session-bridge-token", { method: "POST" }).catch(() => undefined);
  await waitFor(() => expect(screen.getByText("nobody")).toBeInTheDocument());
  expect(router.replace).not.toHaveBeenCalled();
  expect(router.push).not.toHaveBeenCalled();
});

it("leaves for the sign-in page only after the session has ended", async () => {
  open("/services");
  const button = await screen.findByText("lena@example.com");
  let answer: (response: Response) => void = () => undefined;
  vi.mocked(globalThis.fetch).mockImplementationOnce(() => new Promise((resolve) => {
    answer = resolve;
  }));
  fireEvent.click(button);
  await new Promise((resolve) => setTimeout(resolve, 10));
  expect(router.push).not.toHaveBeenCalled();
  expect(screen.getByText("lena@example.com")).toBeInTheDocument();
  answer(new Response(JSON.stringify({ ok: true })));
  await waitFor(() => expect(router.push).toHaveBeenCalledWith("/login"));
  await waitFor(() => expect(screen.queryByText("lena@example.com")).toBeNull());
});

it("opens a rescue link also while the account setup is not finished", async () => {
  globalThis.fetch = vi
    .fn()
    .mockImplementation(async () => new Response(JSON.stringify({ email: "lena@example.com", role: "admin", must_change_password: true })));
  open("/rescue#token");
  expect(await screen.findByText("lena@example.com")).toBeInTheDocument();
});
