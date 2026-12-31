import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { RouteAccount } from "@/components/auth/route-account";
import { ApiError, apiFetch } from "@/lib/api";
import { mergeAuthUI } from "@/lib/auth-ui";
import type { AuthConfigResponse, RouteAuthService } from "@/lib/types";

vi.mock("@/lib/api", async (original) => ({ ...(await original<typeof import("@/lib/api")>()), apiFetch: vi.fn() }));
vi.mock("@/components/providers", () => ({
  useAuth: () => ({ isAuthenticated: true, isLoading: false, user })
}));

const user = { id: 2, email: "lena@example.com", role: "viewer", auth_provider: "local" };
const service = { id: 4, name: "Photos", domain_name: "photos.example.com", path: "/", access_method: "session" } as RouteAuthService;
const config = { providers: [], otp_enabled: false, local_login_disabled: false, passkeys_here: true, ui: mergeAuthUI() } satisfies AuthConfigResponse;

function answer(own: unknown[], asked?: unknown) {
  vi.mocked(apiFetch).mockImplementation(async (path, init) => {
    if (path.includes("session-bridge-token")) throw new ApiError("bridge host is not a service you can access", 403, "forbidden");
    if (init?.method !== "POST") return own as never;
    if (asked instanceof Error) throw asked;
    return asked as never;
  });
}

const show = () => render(<RouteAccount config={config} look={{ ui: config.ui }} service={service} returnTo={null} title="" note="" message={null} />);

describe("asking for access", () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset();
  });
  afterEach(cleanup);

  it("offers it to somebody who is signed in but not let in", async () => {
    answer([], { service_id: 4, status: "open" });
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Ask for access" }));
    expect(await screen.findByText(/An admin has been asked/)).toBeInTheDocument();
    expect(apiFetch).toHaveBeenCalledWith("/api/v1/me/access-requests", { method: "POST", body: '{"service_id":4}' });
  });

  it("does not ask twice", async () => {
    answer([{ service_id: 9, status: "open" }, { service_id: 4, status: "refused" }]);
    show();
    expect(await screen.findByText("Your request was refused.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Ask for access" })).toBeNull();
  });

  it("says when there are too many requests", async () => {
    answer([], new ApiError("wait", 429, "too_many_access_requests"));
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Ask for access" }));
    expect(await screen.findByText("Wait until your other requests are answered.")).toBeInTheDocument();
  });
});
