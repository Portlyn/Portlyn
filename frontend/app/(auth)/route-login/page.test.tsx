import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api";
import { createSessionBridgeToken, getRouteAuthService, requestRouteEmailCode } from "@/lib/auth";
import RouteLoginPage from "./page";

const viewer = { id: 2, email: "viewer@example.com", role: "viewer", auth_provider: "local" };
const service = { id: 1, name: "Jellyfin", domain_name: "test.example.com", path: "/", access_method: "session" };
const auth = vi.hoisted(() => ({ value: {} as Record<string, unknown> }));

vi.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams("serviceId=1&returnTo=https%3A%2F%2Ftest.example.com%2F")
}));

vi.mock("@/components/providers", () => ({ useAuth: () => auth.value }));

vi.mock("@/lib/auth", () => ({
  createSessionBridgeToken: vi.fn(),
  getAuthConfig: vi.fn().mockResolvedValue({ providers: [], otp_enabled: false, ui: {} }),
  getRouteAuthService: vi.fn(),
  login: vi.fn(),
  logoutRequest: vi.fn(),
  requestOTP: vi.fn(),
  requestRouteEmailCode: vi.fn(),
  startProviderLogin: vi.fn(),
  verifyMFA: vi.fn(),
  verifyOTP: vi.fn(),
  verifyRouteEmailCode: vi.fn(),
  verifyRoutePIN: vi.fn()
}));

const signedIn = { isAuthenticated: true, user: viewer, isLoading: false };
const signedOut = { isAuthenticated: false, user: null, isLoading: false };

describe("RouteLoginPage", () => {
  afterEach(cleanup);

  beforeEach(() => {
    vi.mocked(createSessionBridgeToken).mockReset();
    vi.mocked(requestRouteEmailCode).mockReset();
    vi.mocked(getRouteAuthService).mockReset().mockResolvedValue(service as never);
  });

  it("does not retry the session bridge after it was rejected", async () => {
    auth.value = signedIn;
    vi.mocked(createSessionBridgeToken).mockRejectedValue(
      new ApiError("complete account setup or enroll mfa before accessing this endpoint", 403, "bootstrap_required")
    );

    render(<RouteLoginPage />);

    expect(await screen.findByText("Finish setting up your account first.")).toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(createSessionBridgeToken).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(createSessionBridgeToken).toHaveBeenCalledTimes(2));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(createSessionBridgeToken).toHaveBeenCalledTimes(2);
  });

  it("asks for the account on the page of the service", async () => {
    auth.value = signedOut;
    render(<RouteLoginPage />);

    expect(await screen.findByRole("heading", { name: "Sign in to Jellyfin" })).toBeInTheDocument();
    expect(screen.getByLabelText("Email")).toBeInTheDocument();
    expect(screen.getByLabelText("Password")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Email me a code" })).toBeNull();
    expect(createSessionBridgeToken).not.toHaveBeenCalled();
  });

  it("does not open services with single sign-on only for a local account", async () => {
    auth.value = signedIn;
    vi.mocked(getRouteAuthService).mockResolvedValue({ ...service, access_method: "oidc_only" } as never);
    render(<RouteLoginPage />);

    expect(await screen.findByText(/single sign-on is turned off/i)).toBeInTheDocument();
    expect(createSessionBridgeToken).not.toHaveBeenCalled();
  });

  it("offers the accepted providers unless the session came from one of them", async () => {
    vi.mocked(createSessionBridgeToken).mockReturnValue(new Promise(() => undefined));
    const providers = [{ id: 3, name: "Home", kind: "other" }];
    vi.mocked(getRouteAuthService).mockResolvedValue({ ...service, access_method: "oidc_only", providers } as never);
    auth.value = { ...signedIn, user: { ...viewer, sign_in_provider_id: 2 } };
    render(<RouteLoginPage />);
    expect(await screen.findByRole("button", { name: "Continue with Home" })).toBeInTheDocument();
    expect(createSessionBridgeToken).not.toHaveBeenCalled();

    cleanup();
    auth.value = { ...signedIn, user: { ...viewer, sign_in_provider_id: 3 } };
    render(<RouteLoginPage />);
    await waitFor(() => expect(createSessionBridgeToken).toHaveBeenCalledTimes(1));
  });

  it("answers the same whether an address has access or not", async () => {
    auth.value = signedOut;
    vi.mocked(getRouteAuthService).mockResolvedValue({ ...service, access_method: "email_code" } as never);
    vi.mocked(requestRouteEmailCode).mockRejectedValue(
      new ApiError("email domain is not allowed for this route", 403, "email_domain_not_allowed")
    );
    render(<RouteLoginPage />);

    fireEvent.change(await screen.findByLabelText("Email"), { target: { value: "eve@example.org" } });
    fireEvent.click(screen.getByRole("button", { name: "Send code" }));

    expect(await screen.findByText("If eve@example.org has access, a code is on its way.")).toBeInTheDocument();
    expect(screen.queryByText(/not allowed/i)).toBeNull();
  });
});
