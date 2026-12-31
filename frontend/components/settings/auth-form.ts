import type { SettingsForm } from "@/components/settings/use-settings-form";
import { defaultAuthUI, mergeAuthUI, ownText } from "@/lib/auth-ui";
import type { AuthSettings, AuthTexts, AuthUISettings } from "@/lib/types";

type UIKey = keyof AuthUISettings;
export type LookForm = { [K in UIKey as `auth_${K}`]: string };
export type TextsForm = LookForm & { auth_texts: AuthTexts };

const uiKeys = Object.keys(defaultAuthUI) as UIKey[];
const colorKeys = [
  "background_color",
  "background_accent",
  "panel_color",
  "button_color",
  "text_color",
  "muted_text_color"
] as const satisfies UIKey[];

function look(value: (key: UIKey) => string) {
  return Object.fromEntries(uiKeys.map((key) => [`auth_${key}`, value(key)])) as LookForm;
}

/** Texts that were never changed are empty here, the pages then use their standard text. */
function lookFrom(settings: AuthSettings): LookForm {
  const ui = mergeAuthUI(lookOf(settings));
  const shown = new Set<UIKey>([...colorKeys, "brand_name", "logo_url"]);
  return look((key) => (shown.has(key) ? ui[key] : ownText(ui, key, "")));
}

export function lookOf(form: LookForm): AuthUISettings {
  return Object.fromEntries(uiKeys.map((key) => [key, form[`auth_${key}`] ?? ""])) as unknown as AuthUISettings;
}

export function lookPayload(form: TextsForm) {
  return { ...look((key) => form[`auth_${key}`]), auth_texts: form.auth_texts };
}

export const standardColors = Object.fromEntries(colorKeys.map((key) => [`auth_${key}`, defaultAuthUI[key]])) as Partial<LookForm>;

export function toAuthForm(settings: AuthSettings) {
  return {
    ...lookFrom(settings),
    auth_texts: settings.auth_texts ?? {},
    frontend_base_url: settings.frontend_base_url || "",
    update_check_enabled: settings.update_check_enabled ?? true,
    oidc_enabled: settings.oidc_enabled,
    oidc_issuer_url: settings.oidc_issuer_url || "",
    oidc_client_id: settings.oidc_client_id || "",
    oidc_client_secret: "",
    oidc_redirect_url: settings.oidc_redirect_url || "",
    oidc_allowed_email_domains: settings.oidc_allowed_email_domains ?? [],
    oidc_admin_role_claim_path: settings.oidc_admin_role_claim_path || "",
    oidc_admin_role_value: settings.oidc_admin_role_value || "",
    oidc_provider_label: settings.oidc_provider_label || "",
    oidc_allow_email_linking: settings.oidc_allow_email_linking,
    oidc_require_verified_email: settings.oidc_require_verified_email,
    local_login_disabled: settings.local_login_disabled,
    otp_enabled: settings.otp_enabled,
    otp_token_ttl_seconds: String(settings.otp_token_ttl_seconds || 600),
    otp_request_limit: String(settings.otp_request_limit || 5),
    otp_request_window_seconds: String(settings.otp_request_window_seconds || 900),
    require_mfa_for_admins: settings.require_mfa_for_admins,
    smtp_enabled: settings.smtp_enabled,
    smtp_host: settings.smtp_host || "",
    smtp_port: String(settings.smtp_port || 587),
    smtp_username: settings.smtp_username || "",
    smtp_password: "",
    smtp_from_email: settings.smtp_from_email || "",
    smtp_from_name: settings.smtp_from_name || "",
    smtp_encryption: settings.smtp_encryption || "starttls",
    smtp_insecure_skip_verify: settings.smtp_insecure_skip_verify
  };
}

export type AuthForm = ReturnType<typeof toAuthForm>;
export type AuthArea = SettingsForm<AuthSettings, AuthForm>;
