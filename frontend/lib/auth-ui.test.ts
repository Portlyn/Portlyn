import { describe, expect, it } from "vitest";

import { authColors, defaultAuthUI, hasOwnLogo, mergeAuthUI, ownText, ssoLabel } from "@/lib/auth-ui";

const stored = {
  background_color: "#0a0d14",
  background_accent: "#162033",
  panel_color: "#111826",
  button_color: "#2F6FED",
  text_color: "#f8fafc",
  muted_text_color: "#94a3b8"
};

describe("auth page settings", () => {
  it("uses the normal tokens for current and former default colours", () => {
    expect(authColors(mergeAuthUI())).toEqual({});
    expect(authColors(mergeAuthUI(stored))).toEqual({});
  });

  it("overrides only the button when only that was changed", () => {
    const colors = authColors(mergeAuthUI({ ...stored, button_color: "#ffd400" })) as Record<string, string>;
    expect(colors["--accent"]).toBe("#ffd400");
    expect(colors["--on-accent"]).toBe("#18181b");
    expect(colors["--page"]).toBeUndefined();
  });

  it("applies the whole palette when a surface was changed", () => {
    const colors = authColors(mergeAuthUI({ background_color: "#ffffff", text_color: "#111111" })) as Record<string, string>;
    expect(colors["--page"]).toBe("#ffffff");
    expect(colors["--text"]).toBe("#111111");
    expect(colors["--text-2"]).toBe(defaultAuthUI.muted_text_color);
    expect(colors.colorScheme).toBe("light");
    expect(colors["--accent"]).toBeUndefined();
  });

  it("replaces the stored default logo and keeps an own one", () => {
    for (const logo of ["", "  ", "/logo.png", undefined]) {
      expect(mergeAuthUI({ logo_url: logo }).logo_url).toBe("/logo.svg");
    }
    expect(hasOwnLogo(mergeAuthUI({ logo_url: "/logo.png" }))).toBe(false);
    expect(hasOwnLogo(mergeAuthUI({ logo_url: "/family.png" }))).toBe(true);
  });

  it("prefers texts set by an admin", () => {
    expect(ownText(mergeAuthUI(), "login_title", "Sign in")).toBe("Sign in");
    expect(ownText(mergeAuthUI({ login_title: "Hello" }), "login_title", "Sign in")).toBe("Hello");
  });

  it("names the provider on the single sign-on button", () => {
    const config = { oidc_enabled: true, oidc_label: "Keycloak", otp_enabled: false, local_login_disabled: false, passkeys_here: true };
    expect(ssoLabel({ ...config, ui: mergeAuthUI() }, "login_oidc_label")).toBe("Continue with Keycloak");
    expect(ssoLabel({ ...config, ui: mergeAuthUI({ login_oidc_label: "Work account" }) }, "login_oidc_label")).toBe("Work account");
  });
});
