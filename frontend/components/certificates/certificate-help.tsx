"use client";

import { failureTitle, fixFor, progressOf } from "@/components/certificates/certificate-progress";
import styles from "@/components/certificates/certificates.module.css";
import { saveOwnAddresses } from "@/components/domains/own-address";
import { useRecords } from "@/components/domains/use-records";
import { Button, LinkButton } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { Status, type Tone } from "@/components/ui/status";
import { apiFetch } from "@/lib/api";
import { formatRelative, hasDate } from "@/lib/format";
import type { Certificate, DomainDNS, NameLookup } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const tones: Record<ReturnType<typeof progressOf>[number]["state"], Tone> = { ok: "ok", bad: "bad", wait: "wait", off: "off" };

const nextTry = (at: string) => (Date.parse(at) - Date.now() < 60_000 ? "within a minute" : formatRelative(at));

/** How far a certificate has come, what is in the way and the button that helps. */
export function CertificateHelp({
  certificate,
  dns,
  onChanged
}: {
  certificate: Certificate;
  dns: DomainDNS[];
  onChanged: () => Promise<unknown>;
}) {
  const steps = progressOf(certificate);
  const fix = fixFor(certificate, dns);
  const { busy, run } = useAction();
  const records = useRecords(onChanged);

  const apply = async () => {
    if (fix?.kind === "records") {
      await records.create({ domainID: fix.domainID, names: fix.names }, fix.replace);
      return;
    }
    const done = await run(async () => {
      if (fix?.kind === "own-address") {
        const found = await apiFetch<NameLookup>(`/api/v1/domains/lookup?name=${encodeURIComponent(fix.name)}`);
        await saveOwnAddresses(found.public ? found.addresses : []);
      } else if (fix?.kind === "use-dns") {
        await apiFetch(`/api/v1/certificates/${certificate.id}`, {
          method: "PATCH",
          body: JSON.stringify({ challenge_type: "dns-01", dns_provider_id: fix.providerID })
        });
      }
    }, "That did not work.");
    if (done) {
      await onChanged();
    }
  };

  if (steps.length === 0) return null;
  const failed = certificate.status === "failed";
  return (
    <div className={styles.help}>
      <ol className={styles.steps}>
        {steps.map((step) => (
          <li key={step.label} data-state={step.state}>
            <Status tone={tones[step.state]}>{step.label}</Status>
          </li>
        ))}
      </ol>
      {failed ? (
        <Notice
          action={
            fix?.kind === "link" ? (
              <LinkButton href={fix.href}>{fix.label}</LinkButton>
            ) : fix ? (
              <Button busy={busy || records.busy} onClick={() => void apply()}>
                {fix.label}
              </Button>
            ) : null
          }
        >
          <strong className={styles.reason}>{failureTitle(certificate)}</strong>
          {certificate.last_error}
          {certificate.is_auto_renew && hasDate(certificate.next_attempt_at) ? (
            <span className={styles.next}>Next try {nextTry(certificate.next_attempt_at)}</span>
          ) : null}
        </Notice>
      ) : null}
      {records.dialog}
    </div>
  );
}
