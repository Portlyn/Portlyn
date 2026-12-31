"use client";

import { ExternalButton } from "@/components/ui/button";
import { PasswordField, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import type { DNSProviderKind } from "@/lib/types";

/** The credentials of one provider, with the names that the provider itself uses. */
export function ProviderFields({
  kind,
  config,
  onChange,
  errors,
  large
}: {
  kind: DNSProviderKind;
  config: Record<string, string>;
  onChange: (config: Record<string, string>) => void;
  errors: Record<string, string>;
  large?: boolean;
}) {
  const first = kind.fields.find((field) => field.secret);
  const update = (key: string) => (value: string | null) => onChange({ ...config, [key]: value ?? "" });

  return kind.fields.map((field) => {
    if (field.options) {
      return (
        <Select
          key={field.key}
          label={field.label}
          value={config[field.key] || null}
          onChange={update(field.key)}
          options={field.options}
          error={errors[field.key]}
        />
      );
    }
    const Input = field.secret ? PasswordField : TextField;
    return (
      <Input
        key={field.key}
        label={field.label}
        hint={field.hint}
        value={config[field.key] ?? ""}
        onChange={update(field.key)}
        error={errors[field.key]}
        action={
          field === first && kind.key_url ? (
            <ExternalButton variant="link" href={kind.key_url}>
              Create one
            </ExternalButton>
          ) : undefined
        }
        autoComplete="off"
        spellCheck={false}
        large={large}
      />
    );
  });
}
