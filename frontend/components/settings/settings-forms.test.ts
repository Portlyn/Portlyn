import { describe, expect, it } from "vitest";

import { lookPayload, standardColors, toAuthForm } from "@/components/settings/auth-form";
import { wholeNumber } from "@/components/settings/use-settings-form";
import type { AuthSettings } from "@/lib/types";

const stored = {
  auth_brand_name: "Home",
  auth_button_color: "#2f6fed",
  auth_login_title: "Login",
  auth_route_pin_label: "Let me in",
  oidc_enabled: false,
  smtp_port: 465
} as AuthSettings;

describe("toAuthForm", () => {
  it("shows changed texts only and current standard colours", () => {
    const form = toAuthForm(stored);
    expect(form.auth_login_title).toBe("");
    expect(form.auth_route_pin_label).toBe("Let me in");
    expect(form.auth_button_color).toBe(standardColors.auth_button_color);
    expect(form.smtp_port).toBe("465");
    expect(form.oidc_client_secret).toBe("");
  });

  it("sends nothing but the look from the sign-in page area", () => {
    const payload = lookPayload(toAuthForm(stored));
    expect(Object.keys(payload)).toHaveLength(25);
    expect(Object.keys(payload).every((key) => key.startsWith("auth_"))).toBe(true);
    expect(payload.auth_brand_name).toBe("Home");
  });
});

describe("wholeNumber", () => {
  it("takes whole numbers in the range", () => {
    expect(wholeNumber(" 60 ", 60, 100)).toBe(60);
    for (const value of ["", "59", "101", "6.5", "abc"]) {
      expect(wholeNumber(value, 6, 58)).toBeNull();
    }
  });
});
