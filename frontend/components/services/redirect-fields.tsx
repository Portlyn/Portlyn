"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Form, Switch, TextField } from "@/components/ui/field";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { deliveryOf, redirectTarget } from "@/lib/service-delivery";
import { serviceHostname } from "@/lib/service-host";
import type { Service } from "@/lib/types";

export interface RedirectDraft {
  to: string;
  keepPath: boolean;
  permanent: boolean;
}

export const newRedirect: RedirectDraft = { to: "", keepPath: true, permanent: false };

export function redirectPayload(draft: RedirectDraft, ownHost: string, ownPath: string) {
  const target = redirectTarget(draft.to, ownHost, ownPath);
  return "error" in target
    ? null
    : { target_url: target.value, delivery: { redirect: { keep_path: draft.keepPath, permanent: draft.permanent } }, clear_node_id: true };
}

export function RedirectFields({
  draft,
  onChange,
  ownHost,
  ownPath,
  checked
}: {
  draft: RedirectDraft;
  onChange: (next: Partial<RedirectDraft>) => void;
  ownHost: string;
  ownPath: string;
  checked: boolean;
}) {
  const target = redirectTarget(draft.to, ownHost, ownPath);
  return (
    <>
      <TextField
        label="Send visitors to"
        placeholder="https://example.com"
        type="url"
        value={draft.to}
        onChange={(to) => onChange({ to })}
        error={checked && "error" in target && target.error}
        autoCapitalize="none"
        spellCheck={false}
      />
      <Switch label="Keep the rest of the address" hint="/page leads to /page there" checked={draft.keepPath} onChange={(keepPath) => onChange({ keepPath })} />
      <Switch label="Permanent" hint="Search engines take over the new address" checked={draft.permanent} onChange={(permanent) => onChange({ permanent })} />
    </>
  );
}

export function RedirectForm({ id, service, onSubmit }: { id: string; service: Service; onSubmit: (payload: Record<string, unknown>) => void }) {
  const { redirect } = deliveryOf(service);
  const [draft, setDraft] = useState<RedirectDraft>({
    to: service.target_url,
    keepPath: redirect?.keep_path ?? true,
    permanent: redirect?.permanent ?? false
  });
  const [checked, setChecked] = useState(false);
  const ownHost = serviceHostname(service);
  return (
    <Form
      id={id}
      onSubmit={() => {
        const payload = redirectPayload(draft, ownHost, service.path);
        if (payload) onSubmit(payload);
        else setChecked(true);
      }}
    >
      <RedirectFields draft={draft} onChange={(next) => setDraft({ ...draft, ...next })} ownHost={ownHost} ownPath={service.path} checked={checked} />
    </Form>
  );
}

export function RedirectPanel({ service, onEdit }: { service: Service; onEdit: () => void }) {
  const { redirect } = deliveryOf(service);
  return (
    <Panel>
      <PanelHead title="Redirect">
        <Button onClick={onEdit}>Edit</Button>
      </PanelHead>
      <Facts
        narrow
        items={[
          [
            "To",
            <span key="to" className="mono">
              {service.target_url}
            </span>
          ],
          ["Address", redirect?.keep_path ? "The rest is kept" : "Always this page"],
          ["Kind", redirect?.permanent ? "Permanent" : "Temporary"]
        ]}
      />
    </Panel>
  );
}
