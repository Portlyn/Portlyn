import { certificateState, stateTone } from "@/components/certificates/certificate-state";
import styles from "@/components/certificates/certificates.module.css";
import { Status } from "@/components/ui/status";
import type { Certificate } from "@/lib/types";

/** A state in a list, with a shorter text for phones. */
export function CertificateStatus({ certificate, text, short }: { certificate: Certificate; text: string; short?: string }) {
  return (
    <Status tone={stateTone[certificateState(certificate)]} title={certificate.last_error}>
      <span className={styles.long}>{text}</span>
      {short ? <span className={styles.short}>{short}</span> : null}
    </Status>
  );
}
