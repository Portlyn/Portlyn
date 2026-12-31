import { CertificateHelp } from "@/components/certificates/certificate-help";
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
import { Facts } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatDateTime, formatRelative, hasDate } from "@/lib/format";
import type { Certificate, DomainDNS, Service } from "@/lib/types";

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

export function CertificateDetails({
  certificate,
  services,
  dns,
  onChanged
}: {
  certificate: Certificate;
  services: Service[];
  dns: DomainDNS[];
  onChanged: () => Promise<unknown>;
}) {
  const others = otherNames(certificate);
  const users = servicesUsing(certificate, services);
  const provider = certificate.dns_provider?.name;
  const status = <Status tone={stateTone[certificateState(certificate)]}>{stateLabel(certificate)}</Status>;
  const covers = <Names values={[certificateTitle(certificate), ...others]} />;
  const usedBy = users.length > 0 ? <Names values={users.map((service) => service.name)} /> : "No services";

  return (
    <>
      <CertificateHelp certificate={certificate} dns={dns} onChanged={onChanged} />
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
            ["Issuer", issuerName(certificate)],
            !certificate.imported && ["Validation", certificate.challenge_type === "dns-01" ? `DNS${provider ? `, ${provider}` : ""}` : "HTTP"],
            [
              "Renewal",
              certificate.imported
                ? "Import a new file before it expires"
                : !certificate.is_auto_renew
                  ? "Not automatic"
                  : hasDate(certificate.next_renewal_at)
                    ? `Automatic, on ${formatDateTime(certificate.next_renewal_at)}`
                    : "Automatic"
            ],
            hasDate(certificate.issued_at) && ["Issued", formatDateTime(certificate.issued_at)]
          ]}
        />
      </div>
    </>
  );
}
