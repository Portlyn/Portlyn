"use client";

import { useState } from "react";

import { ProviderFields } from "@/components/dns-providers/provider-fields";
import { credentialErrors, credentials, freeName } from "@/components/dns-providers/providers";
import { Select } from "@/components/ui/select";
import { ApiError, apiFetch } from "@/lib/api";
import type { DNSProvider, DNSProviderKind } from "@/lib/types";

/** The credentials of a DNS provider as part of a setup form. `save` answers with the provider once it accepts them. */
export function useProviderSetup(kinds: DNSProviderKind[], providers: DNSProvider[], suggested?: string) {
  const [chosen, setChosen] = useState<string | null>(null);
  const [config, setConfig] = useState<Record<string, string>>({});
  const [checked, setChecked] = useState(false);
  /** Saved by an attempt that the provider refused, the next one corrects it. */
  const [saved, setSaved] = useState<DNSProvider | null>(null);

  const type = chosen ?? suggested ?? null;
  const kind = kinds.find((entry) => entry.type === type);
  const errors = kind ? credentialErrors(kind, config) : {};

  const valid = () => {
    setChecked(true);
    return kind !== undefined && Object.keys(errors).length === 0;
  };

  const save = async () => {
    if (!kind) return null;
    const body = { type: kind.type, config: credentials(kind, config), is_active: true };
    const provider = await (saved
      ? apiFetch<DNSProvider>(`/api/v1/dns-providers/${saved.id}`, { method: "PATCH", body: JSON.stringify(body) })
      : apiFetch<DNSProvider>("/api/v1/dns-providers", {
          method: "POST",
          body: JSON.stringify({ ...body, name: freeName(kind.label, providers.map((item) => item.name)) })
        }));
    setSaved(provider);
    if (provider.last_test_status === "failed" || provider.last_test_status === "unreachable") {
      throw new ApiError(provider.last_test_error, 422, "provider_refused");
    }
    return provider;
  };

  const fields = (
    <>
      <Select
        label="DNS provider"
        value={type}
        onChange={(value) => {
          setChosen(value);
          setConfig({});
        }}
        options={kinds.map((entry) => ({ value: entry.type, label: entry.label }))}
        error={checked && !kind && "Choose your provider"}
      />
      {kind ? <ProviderFields kind={kind} config={config} onChange={setConfig} errors={checked ? errors : {}} large /> : null}
    </>
  );
  return { fields, valid, save };
}
