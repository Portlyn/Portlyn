"use client";

import { byUrgency, certificateState, certificateTitle, expiryText, servicesUsing, stateTone } from "@/components/certificates/certificate-state";
import { LinkButton } from "@/components/ui/button";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import type { Certificate, Service } from "@/lib/types";

/** Of all certificates that cover the service the healthiest one is served. */
export function CertificatePanel({ service, certificates }: { service: Service; certificates: Certificate[] }) {
  const certificate = certificates
    .filter((item) => servicesUsing(item, [service]).length > 0)
    .sort(byUrgency())
    .at(-1);
  return (
    <Panel>
      <PanelHead title="Certificate">
        <LinkButton href="/certificates">All</LinkButton>
      </PanelHead>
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
                ],
                Boolean(certificate.last_error) && ["Problem", certificate.last_error]
              ]
            : [["Name", "None"]]
        }
      />
    </Panel>
  );
}
