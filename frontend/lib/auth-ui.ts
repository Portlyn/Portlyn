import type { CSSProperties } from "react";

import { type Speech, t } from "@/lib/language";
import type { AuthTexts, AuthUISettings } from "@/lib/types";

export const defaultAuthUI: AuthUISettings = {
  brand_name: "Portlyn",
  logo_url: "/logo.svg",
  background_color: "#0d0e11",
  background_accent: "#1f232b",
  panel_color: "#181b20",
  button_color: "#654c96",
  text_color: "#f4f7fb",
  muted_text_color: "#9aa3b2",
  login_title: "Login",
  login_subtitle: "",
  route_login_title: "Login",
  route_login_subtitle: "",
  forbidden_title: "Access denied",
  forbidden_subtitle: "You do not have permission to access this route.",
  login_password_label: "Login",
  login_oidc_label: "Continue with SSO",
  login_otp_request_label: "Request code",
  login_otp_verify_label: "Verify code",
  route_continue_label: "Continue",
  route_oidc_label: "Continue with SSO",
  route_pin_label: "Unlock",
  route_email_send_label: "Send code",
  route_email_verify_label: "Verify code",
  forbidden_retry_label: "Try again"
};

/** With the own texts for the language of the page, which win over the ones for all languages. */
export type LocalUI = AuthUISettings & { own?: AuthTexts[string] };

type ColorKey = "background_color" | "background_accent" | "panel_color" | "button_color" | "text_color" | "muted_text_color";

/** Defaults of earlier versions that are still stored in existing databases. */
const formerDefaults: Record<ColorKey, string[]> = {
  background_color: ["#0a0d14"],
  background_accent: ["#162033", "#121316"],
  panel_color: ["#111826"],
  button_color: ["#2f6fed"],
  text_color: ["#f8fafc"],
  muted_text_color: ["#94a3b8"]
};

export function mergeAuthUI(value?: Partial<AuthUISettings> | null): AuthUISettings {
  const merged = { ...defaultAuthUI, ...value };
  const logo = merged.logo_url?.trim();
  merged.logo_url = !logo || logo === "/logo.png" ? defaultAuthUI.logo_url : logo;
  for (const [key, former] of Object.entries(formerDefaults) as Array<[ColorKey, string[]]>) {
    const color = merged[key]?.trim().toLowerCase();
    if (!color || color === defaultAuthUI[key] || former.includes(color)) {
      merged[key] = defaultAuthUI[key];
    }
  }
  return merged;
}

export function hasOwnLogo(ui: AuthUISettings) {
  return ui.logo_url !== defaultAuthUI.logo_url;
}

/** The text an admin has set, or `standard` as long as the setting was never changed. */
export function ownText(ui: LocalUI, key: keyof AuthUISettings, standard: string) {
  const own = ui.own?.[key]?.trim();
  if (own) {
    return own;
  }
  const text = ui[key]?.trim();
  return text && text !== defaultAuthUI[key] ? text : standard;
}

/** With several providers a text of the admin would be on every button, so it only counts for a single one. */
export function ssoLabel(ui: LocalUI, key: "login_oidc_label" | "route_oidc_label", provider: string, only: boolean, say: Speech["t"] = t) {
  const standard = say("signIn.sso", { provider });
  return only ? ownText(ui, key, standard) : standard;
}

function brightness(color: string) {
  const short = /^#([0-9a-f])([0-9a-f])([0-9a-f])$/i.exec(color.trim());
  const long = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(color.trim());
  const parts = short ? short.slice(1).map((part) => part + part) : long?.slice(1);
  if (!parts) {
    return null;
  }
  const [r, g, b] = parts.map((part) => Number.parseInt(part, 16));
  return r * 0.299 + g * 0.587 + b * 0.114;
}

const mix = (color: string, other: string, share: number) => `color-mix(in srgb, ${color}, ${other} ${share}%)`;

/** Overrides the design tokens with the colours from the settings. Empty for the defaults, so both themes work. */
export function authColors(ui: AuthUISettings): CSSProperties {
  const own = (key: ColorKey) => ui[key] !== defaultAuthUI[key];
  const vars: Record<string, string> = {};
  if (own("button_color")) {
    vars["--accent"] = ui.button_color;
    vars["--accent-hover"] = mix(ui.button_color, "#fff", 12);
    vars["--on-accent"] = (brightness(ui.button_color) ?? 0) > 165 ? "#18181b" : "#fff";
    vars["--focus"] = mix(ui.button_color, "var(--text)", 35);
  }
  if (own("background_color") || own("background_accent") || own("panel_color") || own("text_color") || own("muted_text_color")) {
    const text = ui.text_color;
    const line = mix(text, "transparent", 90);
    vars.colorScheme = (brightness(ui.background_color) ?? 0) > 140 ? "light" : "dark";
    vars["--page"] = ui.background_color;
    vars["--surface"] = ui.panel_color;
    vars["--raised"] = ui.panel_color;
    vars["--hover"] = mix(ui.panel_color, text, 8);
    vars["--text"] = text;
    vars["--text-2"] = ui.muted_text_color;
    vars["--text-3"] = ui.muted_text_color;
    vars["--line"] = line;
    vars["--line-strong"] = mix(text, "transparent", 80);
    vars["--selected"] = mix(text, "transparent", 93);
    vars["--bad-text"] = mix("#ef5350", text, 35);
    vars["--shadow"] = `0 0 0 1px ${line}`;
    if (own("background_accent")) {
      vars.backgroundImage = `linear-gradient(${ui.background_accent}, ${ui.background_color})`;
    }
  }
  return vars as CSSProperties;
}
