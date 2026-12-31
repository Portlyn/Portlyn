"use client";

import { useState } from "react";

import { AccessLimits } from "@/components/access/access-limits";
import { ownRefusal } from "@/components/access/own-access";
import { WhoFields } from "@/components/access/who-fields";
import { DeviceFields } from "@/components/services/device-fields";
import { HoursFields } from "@/components/services/hours-fields";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Form, TextArea } from "@/components/ui/field";
import { type AccessDraft, accessPayload, accessProblem, authPolicyOf, draftOf, effectiveSource, policyBesideGroup, sourceOfGroup, sourceOfService, whoOf } from "@/lib/service-access";
import { limitFields, limitsOf } from "@/lib/limits";
import type { AccessWindow, Group, Service } from "@/lib/types";

/** What to confirm when a change opens the service to people who could not get in before. */
function wideningOf(service: Service, draft: AccessDraft, allowlist: string[], devicesOnly: boolean) {
  const before = whoOf(effectiveSource(service));
  const group = service.service_groups?.find((item) => item.default_access_policy?.access_mode);
  const after = draft.who === "inherit" ? group && whoOf(sourceOfGroup(group)) : draft.who;
  if (after === "public" && before !== "public") {
    return { title: `Make ${service.name} public?`, confirm: "Make public", text: "Anyone can then open it without signing in." };
  }
  if (service.devices_only && !devicesOnly) {
    return { title: `Open ${service.name} outside the tunnel?`, confirm: "Open", text: "Until now it can only be opened from devices in the tunnel." };
  }
  if (service.ip_allowlist.length > 0 && allowlist.length === 0) {
    return {
      title: `Open ${service.name} to every network?`,
      confirm: "Open",
      text: `Until now it can only be reached from ${service.ip_allowlist.join(", ")}.`
    };
  }
  return null;
}

export function AccessForm({
  id,
  service,
  groups,
  onSubmit
}: {
  id: string;
  service: Service;
  groups: Group[];
  onSubmit: (payload: Record<string, unknown>) => void;
}) {
  const [draft, setDraft] = useState(() => draftOf(sourceOfService(service), service.use_group_policy));
  const [limits, setLimits] = useState(() => limitsOf(service));
  const [windows, setWindows] = useState<AccessWindow[]>(service.access_windows ?? []);
  const [message, setMessage] = useState(service.access_message ?? "");
  const [devices, setDevices] = useState({
    devices_only: service.devices_only ?? false,
    device_sign_in_disabled: service.device_sign_in_disabled ?? false
  });
  const [checked, setChecked] = useState(false);
  const [warning, setWarning] = useState<ReturnType<typeof wideningOf>>(null);

  const pinExists = Boolean(service.access_method_config?.pin_configured);
  const problems = accessProblem(draft, pinExists);
  const serviceGroup = service.service_groups?.[0];
  const signsIn = !draft.sso && ["account", "members", "inherit"].includes(draft.who);

  const send = () => {
    const access = accessPayload(draft);
    setWarning(null);
    onSubmit({
      use_group_policy: draft.who === "inherit",
      ...(draft.who === "inherit"
        ? { access_policy: policyBesideGroup(service, draft), auth_policy: "authenticated" }
        : { access_policy: access.policy, auth_policy: authPolicyOf(access.policy) }),
      access_method: access.method,
      access_method_config: access.config,
      access_message: message.trim(),
      ...limitFields(limits),
      ...devices,
      access_windows: windows
    });
  };

  const submit = async () => {
    if (Object.keys(problems).length > 0) {
      setChecked(true);
      return;
    }
    const found = wideningOf(service, draft, limits.allowedIPs, devices.devices_only) ?? (await ownRefusal(limitsOf(service), limits));
    if (found) {
      setWarning(found);
    } else {
      send();
    }
  };

  return (
    <>
      <Form id={id} onSubmit={() => void submit()}>
        <WhoFields
          draft={draft}
          onChange={(next) => setDraft({ ...draft, ...next })}
          groups={groups}
          errors={checked ? problems : {}}
          pinExists={pinExists}
          inheritLabel={serviceGroup || service.use_group_policy ? `As set in ${serviceGroup?.name ?? "the service group"}` : undefined}
          inheritLimited={serviceGroup !== undefined && whoOf(sourceOfGroup(serviceGroup)) === "members"}
        />
        <AccessLimits limits={limits} onChange={(next) => setLimits((current) => ({ ...current, ...next }))} />
        <DeviceFields value={devices} signIn={signsIn} onChange={setDevices} />
        <HoursFields windows={windows} onChange={setWindows} />
        <TextArea label="Message on the sign-in page" placeholder="None" value={message} onChange={setMessage} />
      </Form>
      <ConfirmDialog
        open={warning !== null}
        onClose={() => setWarning(null)}
        onConfirm={send}
        title={warning?.title}
        confirmLabel={warning?.confirm}
      >
        <p>{warning?.text}</p>
      </ConfirmDialog>
    </>
  );
}
