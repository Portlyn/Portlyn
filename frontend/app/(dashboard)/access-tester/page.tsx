"use client";

import { useSearchParams } from "next/navigation";
import { Suspense, useRef, useState } from "react";

import type { ExplainResponse } from "@/components/access-tester/checks";
import { type Outcome, Result } from "@/components/access-tester/result";
import styles from "@/components/access-tester/tester.module.css";
import { WayField, wayPayload } from "@/components/access-tester/way-field";
import { asksForCertificate, CERTIFICATES, type DeviceCertificate } from "@/components/device-certificates/device-certificates";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { FieldRow, Form, TextField } from "@/components/ui/field";
import { More } from "@/components/ui/more";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { displayName } from "@/components/users/users";
import { parseSource } from "@/lib/access-rules";
import { apiFetch } from "@/lib/api";
import type { Service, User } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const empty = { email: "", address: "", path: "", method: "GET", time: "", certificate: "", way: "" };

const methods = ["GET", "POST", "PUT", "PATCH", "DELETE"].map((value) => ({ value, label: value }));

function isAddress(value: string) {
  const result = parseSource(value);
  return "value" in result && !/[!/]/.test(result.value);
}

export default function AccessTesterPage() {
  return (
    <Suspense>
      <AccessTester />
    </Suspense>
  );
}

function AccessTester() {
  const { data, error, reload } = useResource(
    () => Promise.all([apiFetch<Service[]>("/api/v1/services"), apiFetch<User[]>("/api/v1/users"), apiFetch<DeviceCertificate[]>(CERTIFICATES)]),
    "Services could not be loaded."
  );
  const [serviceID, setServiceID] = useState(useSearchParams().get("service"));
  const [draft, setDraft] = useState(empty);
  const [checked, setChecked] = useState(false);
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const resultRef = useRef<HTMLDivElement>(null);
  const { busy, run } = useAction();
  const update = (next: Partial<typeof empty>) => setDraft((current) => ({ ...current, ...next }));

  const [services, users, certificates] = data ?? [[], [], []];
  const service = services.find((item) => String(item.id) === serviceID) ?? services[0];
  const address = draft.address.trim();
  const addressError = address && !isAddress(address) ? "A single IP address" : null;

  const check = async () => {
    if (addressError || !service) {
      setChecked(true);
      return;
    }
    const email = draft.email.trim();
    const done = await run(async () => {
      const response = await apiFetch<ExplainResponse>(`/api/v1/services/${service.id}/explain`, {
        method: "POST",
        body: JSON.stringify({
          user_email: email || undefined,
          client_certificate_id: asksForCertificate(service) ? Number(draft.certificate) || undefined : undefined,
          ...wayPayload(draft.way),
          client_ip: address || undefined,
          path: draft.path.trim() || undefined,
          method: draft.method,
          time: draft.time ? new Date(draft.time).toISOString() : undefined
        })
      });
      setOutcome({ service, asked: { email, address }, response });
    }, "The access could not be checked.");
    if (done) {
      requestAnimationFrame(() => resultRef.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }));
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <div className={styles.layout}>
        <Panel>
          <PanelHead title="Test access" />
          {data ? (
            <div className={styles.form}>
              <Form onSubmit={() => void check()}>
                <Select
                  label="Service"
                  value={service ? String(service.id) : null}
                  options={services.map((item) => ({ value: String(item.id), label: item.name }))}
                  placeholder="No services yet"
                  disabled={services.length === 0}
                  onChange={(id) => {
                    setServiceID(id);
                    update({ way: "" });
                  }}
                />
                <TextField
                  label="User"
                  type="email"
                  list="tester-users"
                  autoComplete="off"
                  placeholder="Not signed in"
                  value={draft.email}
                  onChange={(email) => update({ email })}
                />
                <datalist id="tester-users">
                  {users.map((user) => (
                    <option key={user.id} value={user.email}>
                      {displayName(user)}
                    </option>
                  ))}
                </datalist>
                {service && asksForCertificate(service) ? (
                  <Select
                    label="Device certificate"
                    clearLabel="None"
                    placeholder="None"
                    options={certificates.map((item) => ({ value: String(item.id), label: item.name }))}
                    value={draft.certificate || null}
                    onChange={(certificate) => update({ certificate: certificate ?? "" })}
                  />
                ) : null}
                {service ? <WayField key={service.id} serviceID={service.id} value={draft.way} onChange={(way) => update({ way })} /> : null}
                <TextField
                  label="IP address"
                  hint="Needed for network limits and access rules"
                  placeholder="203.0.113.5"
                  value={draft.address}
                  onChange={(value) => update({ address: value })}
                  error={checked && addressError}
                />
                <More>
                  <FieldRow>
                    <TextField label="Path" placeholder="/" value={draft.path} onChange={(path) => update({ path })} />
                    <Select label="Method" value={draft.method} options={methods} onChange={(method) => update({ method: method ?? "GET" })} />
                  </FieldRow>
                  <TextField
                    label="Time"
                    hint={draft.time ? undefined : "Now, if left empty"}
                    type="datetime-local"
                    value={draft.time}
                    onChange={(time) => update({ time })}
                  />
                </More>
                <Button type="submit" variant="primary" busy={busy} disabled={!service}>
                  Check
                </Button>
              </Form>
            </div>
          ) : error ? null : (
            <LoadingRows />
          )}
        </Panel>
        <div ref={resultRef}>
          <Result outcome={outcome} />
        </div>
      </div>
    </PageStack>
  );
}
