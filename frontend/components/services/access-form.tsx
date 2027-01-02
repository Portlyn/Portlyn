"use client";

import { useState } from "react";

import { AccessLimits } from "@/components/access/access-limits";
import { ownRefusal } from "@/components/access/own-access";
import { usePlaceNames } from "@/components/access/use-known-places";
import { WhoFields } from "@/components/access/who-fields";
import { DeviceFields } from "@/components/services/device-fields";
import { HoursFields } from "@/components/services/hours-fields";
import { isTerminal } from "@/components/services/service-state";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Form, Switch, TextArea } from "@/components/ui/field";
import { More } from "@/components/ui/more";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import { limitFields, limitsOf, sameLimits } from "@/lib/limits";
import { type PlaceNames, placeName } from "@/lib/places";
import {
  type AccessDraft,
  accessPayload,
  accessProblem,
  authPolicyOf,
  draftOf,
  effectiveSource,
  inheritedGroup,
  policyBesideGroup,
  sourceOfGroup,
  sourceOfService,
  whoOf
} from "@/lib/service-access";
import type { AccessWindow, Group, Service, ServiceGroup } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

/** The group with the lowest number decides, so groups before the chosen one have to go. */
function groupIDsFor(service: Service, chosen: number) {
  return [chosen, ...(service.service_groups ?? []).map((group) => group.id).filter((id) => id > chosen)];
}

/** What to confirm when a change opens the service to people who could not get in before. */
function wideningOf(service: Service, draft: AccessDraft, group: ServiceGroup | undefined, allowlist: string[], devicesOnly: boolean, names: PlaceNames) {
  const before = whoOf(effectiveSource(service));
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
      text: `Until now it can only be reached from ${service.ip_allowlist.map((value) => placeName(value, names)).join(", ")}.`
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
  const [staysOpen, setStaysOpen] = useState(service.stays_open ?? false);
  const [devices, setDevices] = useState({
    devices_only: service.devices_only ?? false,
    device_sign_in_disabled: service.device_sign_in_disabled ?? false
  });
  const [limited] = useState(
    !sameLimits(limits, limitsOf()) || windows.length > 0 || message !== "" || staysOpen || devices.devices_only || devices.device_sign_in_disabled
  );
  const [checked, setChecked] = useState(false);
  const [warning, setWarning] = useState<ReturnType<typeof wideningOf>>(null);

  const pinExists = Boolean(service.access_method_config?.pin_configured);
  const problems = accessProblem(draft, pinExists);
  const names = usePlaceNames();
  const serviceGroups = useResource(() => apiFetch<ServiceGroup[]>("/api/v1/service-groups"), "").data ?? service.service_groups ?? [];
  const [groupID, setGroupID] = useState(() => String((inheritedGroup(service) ?? service.service_groups?.[0])?.id ?? ""));
  const serviceGroup = serviceGroups.find((group) => String(group.id) === groupID) ?? serviceGroups[0];
  const signsIn = !draft.sso && ["account", "members", "inherit"].includes(draft.who) && !isTerminal(service.kind);

  const send = () => {
    const access = accessPayload(draft);
    setWarning(null);
    onSubmit({
      use_group_policy: draft.who === "inherit",
      ...(draft.who === "inherit"
        ? {
            access_policy: policyBesideGroup(service, draft),
            auth_policy: "authenticated",
            ...(serviceGroup ? { service_group_ids: groupIDsFor(service, serviceGroup.id) } : {})
          }
        : { access_policy: access.policy, auth_policy: authPolicyOf(access.policy) }),
      access_method: access.method,
      access_method_config: access.config,
      access_message: message.trim(),
      ...limitFields(limits),
      ...devices,
      access_windows: windows,
      stays_open: staysOpen
    });
  };

  const submit = async () => {
    if (Object.keys(problems).length > 0) {
      setChecked(true);
      return;
    }
    const found = wideningOf(service, draft, serviceGroup, limits.allowedIPs, devices.devices_only, names) ?? (await ownRefusal(limitsOf(service), limits));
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
          accountOnly={isTerminal(service.kind)}
          inheritLabel={serviceGroup || service.use_group_policy ? "As set in a service group" : undefined}
          inheritLimited={serviceGroup !== undefined && whoOf(sourceOfGroup(serviceGroup)) === "members"}
        />
        {draft.who === "inherit" && serviceGroup ? (
          <Select
            label="Service group"
            value={String(serviceGroup.id)}
            onChange={(value) => setGroupID(value ?? "")}
            options={serviceGroups.map((group) => ({ value: String(group.id), label: group.name }))}
          />
        ) : null}
        <More label="Limits and message" open={limited}>
          <AccessLimits limits={limits} onChange={(next) => setLimits((current) => ({ ...current, ...next }))} />
          <DeviceFields value={devices} signIn={signsIn} onChange={setDevices} />
          <HoursFields windows={windows} onChange={setWindows} />
          <Switch label="Stays open during a lockdown" checked={staysOpen} onChange={setStaysOpen} />
          <TextArea label="Message on the sign-in page" placeholder="None" value={message} onChange={setMessage} />
        </More>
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
