import { Button, LinkButton } from "@/components/ui/button";
import { Drawer } from "@/components/ui/dialog";
import { Facts } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatDateTime } from "@/lib/format";
import type { ExposureReport, Service } from "@/lib/types";
import styles from "./exposure.module.css";
import { findingsOf, pageAnswered } from "./findings";

function yesNo(value: boolean) {
  return value ? "Yes" : "No";
}

function Report({ service, report }: { service: Service; report: ExposureReport }) {
  const findings = findingsOf(report);
  const afterAnswer = (value: boolean) => (pageAnswered(report) ? yesNo(value) : "Not known");
  return (
    <>
      {findings.length > 0 ? (
        <ul className={styles.findings}>
          {findings.map((finding) => (
            <li key={finding.code}>
              <Status tone={finding.tone}>
                <strong>{finding.label}</strong>
              </Status>
              {finding.why ? <p>{finding.why}</p> : null}
              {finding.fix ? <span>{finding.fix}</span> : null}
              {finding.page === "certificates" ? (
                <LinkButton variant="link" href="/certificates">
                  Open certificates
                </LinkButton>
              ) : finding.page === "settings" ? (
                <LinkButton variant="link" href="/settings?area=https">
                  Open settings
                </LinkButton>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      <div className={styles.checks}>
        <Facts
          items={[
            ["Score", `${report.score} of 100`],
            ["Last check", formatDateTime(report.checked_at)],
            ["Name resolves", yesNo(report.dns_resolvable)],
            ["Certificate valid", report.https_valid ? `Yes, ${report.https_expires_in_days} days left` : "No"],
            ["Redirect to HTTPS", yesNo(report.http_to_https_redirect)],
            ["Access protected", service.access_mode === "public" ? "No, open to everyone" : afterAnswer(report.auth_enforced)],
            ["Country limits", yesNo(report.geoip_configured)],
            ["HSTS header", afterAnswer(report.hsts_present)],
            ["Content policy", afterAnswer(report.csp_present)],
            ["X-Frame-Options", afterAnswer(report.x_frame_options)],
            report.last_error ? ["Error", report.last_error] : null
          ]}
        />
      </div>
    </>
  );
}

export function ExposureDrawer({
  service,
  report,
  checking,
  onCheck,
  onClose
}: {
  service: Service | null;
  report: ExposureReport | undefined;
  checking: boolean;
  onCheck: (service: Service) => void;
  onClose: () => void;
}) {
  return (
    <Drawer
      open={service !== null}
      onClose={onClose}
      title={service?.name ?? ""}
      footer={
        service ? (
          <>
            <LinkButton href={`/services/detail?id=${service.id}`}>Open service</LinkButton>
            <Button variant="primary" busy={checking} onClick={() => onCheck(service)}>
              Check now
            </Button>
          </>
        ) : null
      }
    >
      {service && report ? <Report service={service} report={report} /> : <p>Not checked yet.</p>}
    </Drawer>
  );
}
