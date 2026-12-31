"use client";

import { useEffect, useRef, useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { useSubmit } from "@/components/auth/use-submit";
import { CertificateHelp } from "@/components/certificates/certificate-help";
import { certificateFor, certificateState } from "@/components/certificates/certificate-state";
import { DomainRecords } from "@/components/domains/domain-records";
import { openNames } from "@/components/domains/name-state";
import type { StepFrame } from "@/components/setup/account-step";
import { useProviderSetup } from "@/components/setup/provider-setup";
import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { Status } from "@/components/ui/status";
import { apiFetch } from "@/lib/api";
import type { Certificate, DNSProvider, DNSProviderKind, Domain, DomainDNS } from "@/lib/types";
import { useResource } from "@/lib/use-resource";
import styles from "./setup.module.css";

/** Follows the certificate of the first domain. Nothing here requests a second one. */
export function DomainProgress({
  frame,
  domain,
  served,
  kinds,
  providers,
  onDone
}: {
  frame: StepFrame;
  domain: Domain;
  /** True when the dashboard is already set up for this domain. */
  served: boolean;
  kinds: DNSProviderKind[];
  providers: DNSProvider[];
  onDone: () => void;
}) {
  const { data, reload } = useResource(
    () => Promise.all([apiFetch<Certificate[]>("/api/v1/certificates"), apiFetch<DomainDNS[]>("/api/v1/domains/dns")]),
    "",
    3_000
  );
  const [certificates, all] = data ?? [[], []];
  const dns = all.find((item) => item.domain_id === domain.id);
  const certificate = certificateFor(domain.name, certificates);
  const issued = certificate !== undefined && ["valid", "soon"].includes(certificateState(certificate));
  const [connecting, setConnecting] = useState(false);
  const { busy, error, run } = useSubmit();
  const provider = useProviderSetup(kinds, providers, dns?.suggested_provider_type);
  const stuck = data !== null && !issued && dns !== undefined && dns.dns_provider_id === null;

  // The hub requests the certificate when the name is added and already leads
  // here. When the record comes later, it has to be asked for.
  const state = dns?.names[0]?.state;
  const late = useRef(false);
  useEffect(() => {
    if (state && state !== "here") late.current = true;
    if (state !== "here" || !late.current || certificate) return;
    late.current = false;
    void apiFetch("/api/v1/certificates", { method: "POST", body: JSON.stringify({ names: [domain.name] }) })
      .then(reload)
      .catch(() => {
        late.current = true;
      });
  }, [state, certificate, domain.name, reload]);

  const connect = () => {
    if (!provider.valid()) return;
    void run(
      "connect",
      async () => {
        await provider.save();
        setConnecting(false);
        await reload();
      },
      "The DNS provider could not be connected."
    );
  };

  return (
    <AuthFrame {...frame} title={domain.name}>
      {issued ? <Status tone="ok">Certificate issued</Status> : null}
      {!issued && certificate && !connecting ? <CertificateHelp certificate={certificate} dns={all} onChanged={reload} /> : null}
      {!issued && dns && openNames(dns).length > 0 && !connecting ? (
        <DomainRecords dns={{ ...dns, names: dns.names.slice(0, 1), suggested_provider_type: "" }} kinds={kinds} onChanged={reload} />
      ) : null}
      {connecting ? (
        <Form onSubmit={connect}>
          {provider.fields}
          {error ? <Notice>{error}</Notice> : null}
          <Button type="submit" variant="primary" wide busy={busy !== null}>
            Connect
          </Button>
          <Button variant="quiet" wide onClick={() => setConnecting(false)}>
            Back
          </Button>
        </Form>
      ) : (
        <>
          {issued && !served ? (
            <div className={styles.text}>
              <p>Set this and restart Portlyn to open the dashboard at https://{domain.name}</p>
              <CopyLine value={`FRONTEND_BASE_URL=https://${domain.name}`} />
            </div>
          ) : null}
          {stuck ? (
            <Button wide onClick={() => setConnecting(true)}>
              Use a DNS provider
            </Button>
          ) : null}
          <Button variant={issued || !stuck ? "primary" : "quiet"} wide onClick={onDone}>
            {issued ? "Open dashboard" : "Continue"}
          </Button>
        </>
      )}
    </AuthFrame>
  );
}
