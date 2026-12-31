"use client";

import { useEffect, useState } from "react";

import { CertificateHelp } from "@/components/certificates/certificate-help";
import { byUrgency, certificateState, certificateTitle, expiryText, servicesUsing, stateTone } from "@/components/certificates/certificate-state";
import { LinkButton } from "@/components/ui/button";
import { Facts, Panel, PanelBody, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { apiFetch } from "@/lib/api";
import type { Certificate, DomainDNS, Service } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

/** Of all certificates that cover the service the healthiest one is served. */
export function CertificatePanel({ service }: { service: Service }) {
  const [open, setOpen] = useState(true);
  const { data, reload } = useResource(
    () => Promise.all([apiFetch<Certificate[]>("/api/v1/certificates"), apiFetch<DomainDNS[]>("/api/v1/domains/dns")]),
    "",
    open ? 3_000 : 60_000
  );
  const [certificates, dns] = data ?? [[], []];
  const certificate = certificates
    .filter((item) => servicesUsing(item, [service]).length > 0)
    .sort(byUrgency())
    .at(-1);
  useEffect(() => {
    if (data) setOpen(certificate !== undefined && certificateState(certificate) === "waiting");
  }, [data, certificate]);

  if (!data) return null;
  const working = certificate && certificateState(certificate) !== "waiting" && certificate.status !== "failed";
  return (
    <Panel>
      <PanelHead title="Certificate">
        <LinkButton href="/certificates">All</LinkButton>
      </PanelHead>
      {certificate && !working ? (
        <PanelBody>
          <CertificateHelp certificate={certificate} dns={dns} onChanged={reload} />
        </PanelBody>
      ) : (
        <Facts
          narrow
          items={
            certificate
              ? [
                  ["Name", certificateTitle(certificate)],
                  [
                    "Expires",
                    <Status key="expires" tone={stateTone[certificateState(certificate)]}>
                      {expiryText(certificate).text}
                    </Status>
                  ]
                ]
              : [["Name", "None"]]
          }
        />
      )}
    </Panel>
  );
}
