"use client";

import { useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { useSubmit } from "@/components/auth/use-submit";
import { hostnameError } from "@/components/domains/domain-form";
import { nameState, rootOrSubdomain } from "@/components/domains/name-state";
import { OwnAddress } from "@/components/domains/own-address";
import { useNameLookup } from "@/components/domains/use-name-lookup";
import type { StepFrame } from "@/components/setup/account-step";
import { useProviderSetup } from "@/components/setup/provider-setup";
import { Button } from "@/components/ui/button";
import { Form, Segments, TextField } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { Status } from "@/components/ui/status";
import { apiFetch } from "@/lib/api";
import type { DNSProvider, DNSProviderKind, Domain } from "@/lib/types";
import styles from "./setup.module.css";

const FORM = "domain-name";

type Way = "record" | "provider";

/** Asks for the first domain. A name that already leads here needs nothing else. */
export function DomainName({
  frame,
  kinds,
  providers,
  onAdded,
  onSkip
}: {
  frame: StepFrame;
  kinds: DNSProviderKind[];
  providers: DNSProvider[];
  onAdded: (domain: Domain) => void;
  onSkip: () => void;
}) {
  const { busy, error, run } = useSubmit();
  const [value, setValue] = useState("");
  const [way, setWay] = useState<Way>("record");
  const [checked, setChecked] = useState(false);
  const name = value.trim().toLowerCase();
  const problem = !name.includes(".") ? "A name such as portlyn.example.com" : hostnameError(name, []);
  const { lookup, busy: looking, again } = useNameLookup(problem ? null : name);
  const provider = useProviderSetup(kinds, providers, lookup?.public ? lookup.suggested_provider_type : undefined);

  const found = lookup?.public ? lookup : null;
  const ready = found ? found.state === "here" || found.state === "cloudflare" || found.dns_provider_id !== null : false;
  const open = found !== null && !ready;
  const withProvider = open && way === "provider";
  const state = found ? nameState(found.state, found.addresses) : null;
  const records = found?.records.filter((record) => record.name === name) ?? [];

  const submit = () => {
    setChecked(true);
    if (problem || (withProvider && !provider.valid())) return;
    void run(
      "save",
      async () => {
        const saved = withProvider ? await provider.save() : null;
        onAdded(
          await apiFetch<Domain>("/api/v1/domains", {
            method: "POST",
            body: JSON.stringify({ name, type: rootOrSubdomain(name), ...(saved ? { dns_provider_id: saved.id } : {}) })
          })
        );
      },
      "The domain could not be added."
    );
  };

  return (
    <AuthFrame {...frame} title="Add your domain">
      <Form id={FORM} onSubmit={submit}>
        <TextField
          label="Domain"
          placeholder="portlyn.example.com"
          value={value}
          onChange={setValue}
          hint={
            state ? (
              <Status tone={state.tone === "bad" ? "warn" : state.tone}>{state.text}</Status>
            ) : lookup ? (
              <Status tone="off">Only works in your network</Status>
            ) : looking ? (
              <Status tone="wait">Checking</Status>
            ) : undefined
          }
          error={checked && problem}
          autoCapitalize="none"
          autoComplete="off"
          spellCheck={false}
          large
        />
        {open ? (
          <div>
            <Segments
              label="How to connect the name"
              value={way}
              onChange={setWay}
              options={[
                { value: "record", label: "DNS record" },
                { value: "provider", label: "DNS provider" }
              ]}
            />
          </div>
        ) : null}
        {withProvider ? provider.fields : null}
      </Form>
      {open && !withProvider && records.length === 0 ? <OwnAddress onSaved={again} large /> : null}
      {open && !withProvider && records.length > 0 ? (
        <>
          {records.map((record) => (
            <div key={record.type} className={styles.record}>
              <span>
                {record.type} record for {record.name}
              </span>
              <CopyLine value={record.value} />
            </div>
          ))}
          <Button wide busy={looking} onClick={() => void again()}>
            Check again
          </Button>
        </>
      ) : null}
      {error ? <Notice>{error}</Notice> : null}
      <Button type="submit" form={FORM} variant="primary" wide busy={busy !== null} disabled={!problem && looking}>
        {ready || withProvider ? "Get certificate" : "Add domain"}
      </Button>
      <Button variant="quiet" wide disabled={busy !== null} onClick={onSkip}>
        Skip for now
      </Button>
    </AuthFrame>
  );
}
