import { FieldGroup } from "@/components/settings/area-panel";
import { Switch } from "@/components/ui/field";

export interface DeviceAccess {
  devices_only: boolean;
  device_sign_in_disabled: boolean;
}

/** `signIn` is false where nobody signs in with an account, or only through single sign-on. */
export function DeviceFields({ value, signIn, onChange }: { value: DeviceAccess; signIn: boolean; onChange: (next: DeviceAccess) => void }) {
  return (
    <FieldGroup title="Devices in the tunnel">
      <Switch label="Only from devices" checked={value.devices_only} onChange={(devices_only) => onChange({ ...value, devices_only })} />
      {signIn ? (
        <Switch
          label="Signed in by device"
          checked={!value.device_sign_in_disabled}
          onChange={(on) => onChange({ ...value, device_sign_in_disabled: !on })}
        />
      ) : null}
    </FieldGroup>
  );
}
