"use client";

import { IconPencil, IconTrash } from "@tabler/icons-react";

import { CertificateDetails } from "@/components/certificates/certificate-details";
import { CertificateForm } from "@/components/certificates/certificate-form";
import { certificateState, certificateTitle } from "@/components/certificates/certificate-state";
import { ImportForm } from "@/components/certificates/import-form";
import type { PemPayload } from "@/components/certificates/pem";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { RowMenu } from "@/components/ui/menu";
import type { Certificate, CertificatePayload, DNSProvider, DomainDNS, Service } from "@/lib/types";

const FORM = "certificate-form";

export type DrawerMode = "details" | "edit" | "import";

export function CertificateDrawer({
  open,
  onClose,
  mode,
  onMode,
  certificate,
  dns,
  providers,
  services,
  busy,
  onSave,
  onImport,
  onRenew,
  onDelete,
  onChanged
}: {
  open: boolean;
  onClose: () => void;
  mode: DrawerMode;
  onMode: (mode: DrawerMode) => void;
  /** Without one the drawer adds a new certificate, from a file in the mode "import". */
  certificate: Certificate | null;
  dns: DomainDNS[];
  providers: DNSProvider[];
  services: Service[];
  busy: boolean;
  onSave: (payload: CertificatePayload) => Promise<boolean>;
  onImport: (payload: PemPayload) => Promise<boolean>;
  onRenew: (certificate: Certificate) => void;
  onDelete: (certificate: Certificate) => void;
  onChanged: () => Promise<unknown>;
}) {
  const back = certificate ? () => onMode("details") : onClose;
  const importing = mode === "import";

  if (!certificate || mode !== "details") {
    return (
      <Drawer
        open={open}
        onClose={onClose}
        title={certificate ? certificateTitle(certificate) : importing ? "Import certificate" : "New certificate"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={back} submitLabel={importing ? "Import" : certificate ? "Save" : "Create"} />}
      >
        {importing ? (
          <ImportForm id={FORM} onSubmit={(payload) => void onImport(payload).then((done) => done && back())} />
        ) : (
          <CertificateForm id={FORM} item={certificate} providers={providers} onSubmit={(payload) => void onSave(payload).then((saved) => saved && back())} />
        )}
      </Drawer>
    );
  }

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title={certificateTitle(certificate)}
      footer={
        <>
          <RowMenu
            label="More actions"
            entries={[
              !certificate.imported && { label: "Edit", icon: <IconPencil />, onSelect: () => onMode("edit") },
              { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => onDelete(certificate) }
            ]}
          />
          {certificate.imported ? (
            <Button variant="primary" onClick={() => onMode("import")}>
              Replace the file
            </Button>
          ) : (
            <Button variant="primary" busy={busy} disabled={certificateState(certificate) === "waiting"} onClick={() => onRenew(certificate)}>
              {certificate.status === "failed" ? "Try again" : "Renew"}
            </Button>
          )}
        </>
      }
    >
      <CertificateDetails certificate={certificate} services={services} dns={dns} onChanged={onChanged} />
    </Drawer>
  );
}
