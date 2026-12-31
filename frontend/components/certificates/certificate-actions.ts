import { certificateState } from "@/components/certificates/certificate-state";
import type { Certificate } from "@/lib/types";

export type CertificateAction = "renew" | "retry" | "sync-status";

/** A certificate that failed or never arrived is retried, any other one is renewed. */
export function renewal(certificate: Certificate): { action: CertificateAction; label: string } {
  const state = certificateState(certificate);
  return state === "waiting" || certificate.status === "failed"
    ? { action: "retry", label: "Retry" }
    : { action: "renew", label: "Renew" };
}
