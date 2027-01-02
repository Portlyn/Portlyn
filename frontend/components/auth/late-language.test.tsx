import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import OIDCCallbackPage from "@/app/(auth)/oidc/callback/page";
import RouteLoginPage from "@/app/(auth)/route-login/page";
import { ApiError } from "@/lib/api";
import { t } from "@/lib/language";

const page = vi.hoisted(() => {
  window.localStorage.setItem("portlyn-language", "de");
  let arrive = () => {};
  const language = new Promise<void>((resolve) => {
    arrive = resolve;
  });
  return { arrive: () => arrive(), language };
});

vi.mock("@/locales/de.json", async (original) => {
  await page.language;
  return original();
});
vi.mock("next/navigation", () => ({ useSearchParams: () => new URLSearchParams("serviceId=1") }));
vi.mock("@/components/providers", () => ({ useAuth: () => ({ user: null, isLoading: false }) }));
vi.mock("@/lib/auth", () => ({
  finishOIDCLogin: vi.fn(),
  getAuthConfig: () => Promise.resolve({ ui: {} }),
  getRouteAuthService: () => Promise.reject(new ApiError("bad gateway", 502, "strange"))
}));

afterEach(cleanup);

it("shows errors in the language of the page, also when they come before the language", async () => {
  render(
    <>
      <RouteLoginPage />
      <OIDCCallbackPage />
    </>
  );
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(t("signIn.title")).toBe("Sign in");
  page.arrive();

  expect(await screen.findByText("Der Server hat nicht geantwortet.")).toBeInTheDocument();
  expect(await screen.findByText("Die Antwort des Anmeldedienstes ist unvollständig.")).toBeInTheDocument();
});
