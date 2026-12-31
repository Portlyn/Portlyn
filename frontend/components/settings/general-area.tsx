import { AreaPanel } from "@/components/settings/area-panel";
import type { AuthArea } from "@/components/settings/auth-form";
import { Switch, TextField } from "@/components/ui/field";

export function GeneralArea({ settings, form, update, save, busy }: AuthArea) {
  const fixed = settings.update_check_env_disabled;
  return (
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
      <Switch
        label="Look for new versions"
        disabled={fixed}
        hint={fixed ? "Turned off by UPDATE_CHECK on the server" : "Asks GitHub every 12 hours, installs nothing"}
        checked={!fixed && form.update_check_enabled}
        onChange={(update_check_enabled) => update({ update_check_enabled })}
      />
    </AreaPanel>
  );
}
