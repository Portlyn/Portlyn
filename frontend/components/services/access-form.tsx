"use client";

import { useState } from "react";

import { AccessLimits } from "@/components/access/access-limits";
import { WhoFields } from "@/components/access/who-fields";
import { HoursFields } from "@/components/services/hours-fields";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Form, TextArea } from "@/components/ui/field";
import { type AccessDraft, accessPayload, accessProblem, authPolicyOf, draftOf, effectiveSource, sourceOfGroup, sourceOfService, whoOf } from "@/lib/service-access";
import type { AccessWindow, Group, Service } from "@/lib/types";

/** What to confirm when a change opens the service to people who could not get in before. */
function wideningOf(service: Service, draft: AccessDraft, allowlist: string[]) {
  const before = whoOf(effectiveSource(service));
  const group = service.service_groups?.find((item) => item.default_access_policy?.access_mode);
  const after = draft.who === "inherit" ? group && whoOf(sourceOfGroup(group)) : draft.who;
  if (after === "public" && before !== "public") {
    return { title: `Make ${service.name} public?`, confirm: "Make public", text: "Anyone can then open it without signing in." };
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
  const [limits, setLimits] = useState({
    allowedIPs: service.ip_allowlist ?? [],
    blockedIPs: service.ip_blocklist ?? [],
    allowedCountries: service.allowed_countries ?? [],
    blockedCountries: service.blocked_countries ?? []
  });
  const [windows, setWindows] = useState<AccessWindow[]>(service.access_windows ?? []);
  const [message, setMessage] = useState(service.access_message ?? "");
  const [checked, setChecked] = useState(false);
  const [warning, setWarning] = useState<ReturnType<typeof wideningOf>>(null);

  const pinExists = Boolean(service.access_method_config?.pin_configured);
  const problems = accessProblem(draft, pinExists);
  const serviceGroup = service.service_groups?.[0];

  const send = () => {
    const access = accessPayload(draft);
    setWarning(null);
    onSubmit({
      use_group_policy: draft.who === "inherit",
      ...(draft.who === "inherit"
        ? { auth_policy: "authenticated" }
        : { access_policy: access.policy, auth_policy: authPolicyOf(access.policy) }),
      access_method: access.method,
      access_method_config: access.config,
      access_message: message.trim(),
      ip_allowlist: limits.allowedIPs,
      ip_blocklist: limits.blockedIPs,
      allowed_countries: limits.allowedCountries,
      blocked_countries: limits.blockedCountries,
      access_windows: windows
    });
  };

  const submit = () => {
    if (Object.keys(problems).length > 0) {
      setChecked(true);
      return;
    }
    const widening = wideningOf(service, draft, limits.allowedIPs);
    if (widening) {
      setWarning(widening);
    } else {
      send();
    }
  };

  return (
    <>
      <Form id={id} onSubmit={submit}>
        <WhoFields
          draft={draft}
          onChange={(next) => setDraft({ ...draft, ...next })}
          groups={groups}
          errors={checked ? problems : {}}
          pinExists={pinExists}
          inheritLabel={serviceGroup || service.use_group_policy ? `As set in ${serviceGroup?.name ?? "the service group"}` : undefined}
        />
        <AccessLimits {...limits} onChange={(next) => setLimits({ ...limits, ...next })} />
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
