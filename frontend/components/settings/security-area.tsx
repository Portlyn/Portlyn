import { AreaPanel } from "@/components/settings/area-panel";
import type { AuthArea } from "@/components/settings/auth-form";
import { durationLabel, nameList, onOff } from "@/components/system/labels";
import { Switch } from "@/components/ui/field";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import type { SystemOverview } from "@/lib/types";

export function SecurityArea({ settings, form, update, save, busy, overview }: AuthArea & { overview: SystemOverview | null }) {
  const without = overview?.security.admins_without_mfa ?? 0;
  const cookieFlags = [
    settings.cookie_secure ? "Secure" : "Not marked as secure",
    settings.cookie_http_only ? "HttpOnly" : "",
    `SameSite ${settings.cookie_same_site_session}`
  ];
  return (
    <>
      <AreaPanel title="Security" busy={busy} onSave={() => void save({ require_mfa_for_admins: form.require_mfa_for_admins })}>
        <Switch
          label="Admins need a second factor"
          disabled={settings.require_mfa_for_admins_fixed}
          hint={
            settings.require_mfa_for_admins_fixed
              ? "Set by REQUIRE_MFA_FOR_ADMINS on the server"
              : without > 0
                ? `${without} ${without === 1 ? "admin does" : "admins do"} not have one yet`
                : undefined
          }
          checked={form.require_mfa_for_admins}
          onChange={(require_mfa_for_admins) => update({ require_mfa_for_admins })}
        />
      </AreaPanel>
      <Panel>
        <PanelHead title="Cannot be changed here" />
        <Facts
          items={[
            ["Sign-in lasts", durationLabel(settings.refresh_token_ttl_seconds)],
            ["Access token lasts", durationLabel(settings.jwt_ttl_seconds)],
            [
              "Sign-in attempts",
              `${settings.auth_rate_limit_attempts ?? 0} within ${durationLabel(settings.auth_rate_limit_window_seconds)}`
            ],
            ["Session cookie", cookieFlags.filter(Boolean).join(", ")],
            ["Renewal cookie", `SameSite ${settings.cookie_same_site_refresh}`],
            ["CSRF protection", onOff(settings.csrf_enabled)],
            overview ? ["Security headers", onOff(overview.security.security_headers_enabled)] : null,
            overview ? ["Nodes sign in with", nameList([overview.security.node_heartbeat_auth_mode])] : null
          ]}
        />
      </Panel>
    </>
  );
}
