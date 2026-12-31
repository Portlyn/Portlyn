"use client";

import { IconCertificate, IconRefresh, IconTrash } from "@tabler/icons-react";
import { CertificateDetails } from "@/components/certificates/certificate-details";
import { CertificateForm } from "@/components/certificates/certificate-form";
import { type CertificateAction, renewal } from "@/components/certificates/certificate-actions";
import { certificateTitle } from "@/components/certificates/certificate-state";
import { ImportForm, type PemPayload } from "@/components/certificates/import-form";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { RowMenu } from "@/components/ui/menu";
import type { Certificate, CertificatePayload, DNSProvider, Domain, Service } from "@/lib/types";

const FORM = "certificate-form";

export type DrawerMode = "details" | "edit" | "import";

export function CertificateDrawer({
  open,
  onClose,
  mode,
  onMode,
  certificate,
  domains,
  providers,
  services,
  busy,
  onSave,
  onImport,
  onAction,
  onDelete
}: {
  open: boolean;
  onClose: () => void;
  mode: DrawerMode;
  onMode: (mode: DrawerMode) => void;
  /** Without one the drawer creates a new certificate. */
  certificate: Certificate | null;
  domains: Domain[];
  providers: DNSProvider[];
  services: Service[];
  busy: boolean;
  onSave: (payload: CertificatePayload) => Promise<boolean>;
  onImport: (certificate: Certificate, payload: PemPayload) => Promise<boolean>;
  onAction: (certificate: Certificate, action: CertificateAction) => void;
  onDelete: (certificate: Certificate) => void;
}) {
  const back = () => onMode("details");

  if (!certificate) {
    return (
      <Drawer
        open={open}
        onClose={onClose}
        title="New certificate"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={onClose} submitLabel="Create" />}
      >
        <CertificateForm
          id={FORM}
          item={null}
          domains={domains}
          providers={providers}
          onSubmit={(payload) => void onSave(payload).then((saved) => saved && onClose())}
        />
      </Drawer>
    );
  }

  const next = renewal(certificate);
  return (
    <Drawer
      open={open}
      onClose={onClose}
      title={certificateTitle(certificate)}
      footer={
        mode === "details" ? (
          <>
            <RowMenu
              label="More actions"
              entries={[
                { label: "Check status", icon: <IconRefresh />, disabled: busy, onSelect: () => onAction(certificate, "sync-status") },
                { label: "Import PEM", icon: <IconCertificate />, onSelect: () => onMode("import") },
                "line",
                { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => onDelete(certificate) }
              ]}
            />
            <Button onClick={() => onMode("edit")}>Edit</Button>
            <Button variant="primary" busy={busy} onClick={() => onAction(certificate, next.action)}>
              {next.label}
            </Button>
          </>
        ) : (
          <DrawerButtons form={FORM} busy={busy} onCancel={back} submitLabel={mode === "edit" ? "Save" : "Import"} />
        )
      }
    >
      {mode === "edit" ? (
        <CertificateForm
          id={FORM}
          item={certificate}
          domains={domains}
          providers={providers}
          onSubmit={(payload) => void onSave(payload).then((saved) => saved && back())}
        />
      ) : mode === "import" ? (
        <ImportForm id={FORM} onSubmit={(payload) => void onImport(certificate, payload).then((done) => done && back())} />
      ) : (
        <CertificateDetails certificate={certificate} services={services} />
      )}
    </Drawer>
  );
}
