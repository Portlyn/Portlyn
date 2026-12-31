import { AreaPanel } from "@/components/settings/area-panel";
import type { AuthArea } from "@/components/settings/auth-form";
import { Switch } from "@/components/ui/field";

/** Only worth showing when there is another way to sign in. */
export function PasswordPanel({ form, update, save, busy }: AuthArea) {
  return (
    <AreaPanel title="Passwords" busy={busy} onSave={() => void save({ local_login_disabled: form.local_login_disabled })}>
      <Switch
        label="Turn off sign-in with password"
        hint="The emergency sign-in keeps working"
        checked={form.local_login_disabled}
        onChange={(local_login_disabled) => update({ local_login_disabled })}
      />
    </AreaPanel>
  );
}
