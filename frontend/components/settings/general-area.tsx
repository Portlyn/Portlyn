import { AreaPanel } from "@/components/settings/area-panel";
import type { AuthArea } from "@/components/settings/auth-form";
import { listenLabel, onOff } from "@/components/system/labels";
import { LinkButton } from "@/components/ui/button";
import { Switch, TextField } from "@/components/ui/field";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import type { SystemOverview } from "@/lib/types";

export function GeneralArea({ settings, form, update, save, busy, overview }: AuthArea & { overview: SystemOverview | null }) {
  const fixed = settings.update_check_env_disabled;
  return (
    <>
      <AreaPanel
        title="General"
        busy={busy}
        onSave={() =>
          void save({
            frontend_base_url: form.frontend_base_url,
            ...(fixed ? {} : { update_check_enabled: form.update_check_enabled })
          })
        }
      >
        <TextField
          label="Address of the dashboard"
          hint="Services send visitors here to sign in"
          type="url"
          placeholder="https://portlyn.example.com"
          value={form.frontend_base_url}
          onChange={(frontend_base_url) => update({ frontend_base_url })}
        />
        {fixed ? null : (
          <Switch
            label="Look for new versions"
            hint="Asks GitHub every 12 hours, installs nothing"
            checked={form.update_check_enabled}
            onChange={(update_check_enabled) => update({ update_check_enabled })}
          />
        )}
      </AreaPanel>
      {overview ? (
        <Panel>
          <PanelHead title="Cannot be changed here">
            <LinkButton href="/system">All details</LinkButton>
          </PanelHead>
          <Facts
            items={[
              ["Version", overview.runtime.version],
              fixed ? ["New versions", "Not looked for, UPDATE_CHECK is false"] : null,
              ["Dashboard and API", listenLabel(overview.runtime.http_addr)],
              ["Services, HTTP", listenLabel(overview.runtime.proxy_http_addr)],
              ["Services, HTTPS", listenLabel(overview.runtime.proxy_https_addr)],
              ["Redirect to HTTPS", onOff(overview.runtime.redirect_http_to_https)],
              ["HTTPS", onOff(overview.runtime.tls_enabled)],
              ["Automatic certificates", onOff(overview.runtime.acme_enabled)]
            ]}
          />
        </Panel>
      ) : null}
    </>
  );
}
