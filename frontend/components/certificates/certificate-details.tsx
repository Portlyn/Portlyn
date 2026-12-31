import styles from "@/components/certificates/certificates.module.css";
import {
  certificateState,
  certificateTitle,
  expiryText,
  issuerName,
  otherNames,
  servicesUsing,
  stateTone
} from "@/components/certificates/certificate-state";
import { plural } from "@/components/domains/plural";
import { Notice } from "@/components/ui/notice";
import { Facts } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatDateTime, formatRelative, hasDate } from "@/lib/format";
import type { Certificate, Service } from "@/lib/types";

function stateLabel(certificate: Certificate) {
  const state = certificateState(certificate);
  return state === "valid" ? "Valid" : state === "soon" ? "Expires soon" : (expiryText(certificate).short ?? expiryText(certificate).text);
}

function Names({ values }: { values: string[] }) {
  return (
    <div className={styles.names}>
      {values.map((value) => (
        <span key={value}>{value}</span>
      ))}
    </div>
  );
}

export function CertificateDetails({ certificate, services }: { certificate: Certificate; services: Service[] }) {
  const others = otherNames(certificate);
  const users = servicesUsing(certificate, services);
  const provider = certificate.dns_provider?.name;
  const status = <Status tone={stateTone[certificateState(certificate)]}>{stateLabel(certificate)}</Status>;
  const covers = <Names values={[certificateTitle(certificate), ...others]} />;
  const usedBy = users.length > 0 ? <Names values={users.map((service) => service.name)} /> : "No services";

  return (
    <>
      {certificate.last_error ? (
        <div className={styles.notice}>
          <Notice>
            {certificate.last_error}
            {certificate.failure_count > 0 ? (
              <>
                <br />
                {plural(certificate.failure_count, "failed attempt")}
                {certificate.is_auto_renew && hasDate(certificate.next_attempt_at)
                  ? `, next automatic retry ${formatDateTime(certificate.next_attempt_at)}`
                  : ""}
              </>
            ) : null}
          </Notice>
        </div>
      ) : null}
      <div className={styles.facts}>
        <Facts
          items={[
            ["Status", status],
            hasDate(certificate.expires_at) && [
              "Expires",
              <>
                {formatDateTime(certificate.expires_at)}
                <span className="muted">, {formatRelative(certificate.expires_at)}</span>
              </>
            ],
            ["Covers", covers],
            ["Used by", usedBy],
            ["Domain", certificate.domain?.name ?? certificate.domain_id],
            ["Issuer", issuerName(certificate)],
            [
              "Validation",
              certificate.challenge_type === "dns-01" ? `DNS${provider ? `, ${provider}` : ""}` : "HTTP"
            ],
            [
              "Renewal",
              certificate.is_auto_renew ? `Automatic, ${certificate.renewal_window_days} days before expiry` : "Not automatic"
            ],
            certificate.is_auto_renew && hasDate(certificate.next_renewal_at) && ["Next renewal", formatDateTime(certificate.next_renewal_at)],
            ["Issued", formatDateTime(certificate.issued_at, "Unknown")],
            ["Last check", formatDateTime(certificate.last_checked_at)]
          ]}
        />
      </div>
    </>
  );
}
