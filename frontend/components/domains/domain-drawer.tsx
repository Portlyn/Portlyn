"use client";

import { IconRefresh } from "@tabler/icons-react";
import type { ReactNode } from "react";

import { DomainForm } from "@/components/domains/domain-form";
import { DomainRecords } from "@/components/domains/domain-records";
import styles from "@/components/domains/domains.module.css";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { Facts } from "@/components/ui/panel";
import type { DNSProvider, DNSProviderKind, Domain, DomainDNS, DomainPayload } from "@/lib/types";

const FORM = "domain-form";

export function DomainDrawer({
  open,
  onClose,
  editing,
  onEdit,
  domain,
  dns,
  dnsLoaded,
  kinds,
  taken,
  providers,
  services,
  certificate,
  busy,
  onSave,
  onChanged
}: {
  open: boolean;
  onClose: () => void;
  editing: boolean;
  onEdit: (editing: boolean) => void;
  /** Without one the drawer adds a new domain. */
  domain: Domain | null;
  dns: DomainDNS | undefined;
  dnsLoaded: boolean;
  kinds: DNSProviderKind[];
  taken: string[];
  providers: DNSProvider[];
  services: number;
  certificate: ReactNode;
  busy: boolean;
  onSave: (payload: DomainPayload) => void;
  onChanged: () => Promise<unknown>;
}) {
  if (!domain || editing) {
    return (
      <Drawer
        open={open}
        onClose={onClose}
        title={domain?.name ?? "New domain"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={domain ? () => onEdit(false) : onClose} submitLabel={domain ? "Save" : "Create"} />}
        source={{ section: "domains", id: domain?.id }}
      >
        <DomainForm key={domain?.id ?? "new"} id={FORM} item={domain} taken={taken} providers={providers} onSubmit={onSave} />
      </Drawer>
    );
  }
  const provider = providers.find((item) => item.id === (dns?.dns_provider_id ?? domain.dns_provider_id));
  const networks = (list: string[] | undefined) => (list?.length ? list.join(", ") : null);
  const allowed = networks(domain.ip_allowlist);
  const blocked = networks(domain.ip_blocklist);

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title={domain.name}
      footer={
        <>
          {dns ? (
            <Button busy={busy} onClick={() => void onChanged()}>
              <IconRefresh />
              Check again
            </Button>
          ) : null}
          <Button variant="primary" onClick={() => onEdit(true)}>
            Edit
          </Button>
        </>
      }
    >
      <div className={styles.section}>
        {dns ? <DomainRecords dns={dns} kinds={kinds} onChanged={onChanged} /> : dnsLoaded ? null : <LoadingRows rows={2} />}
        <div className={dns || !dnsLoaded ? styles.facts : styles.onlyFacts}>
          <Facts
            items={[
              ["Certificate", certificate],
              ["Services", services || "None"],
              dns !== undefined && ["DNS provider", provider?.name ?? "None"],
              allowed !== null && ["Allowed networks", allowed],
              blocked !== null && ["Blocked networks", blocked],
              domain.notes !== "" && ["Notes", domain.notes]
            ]}
          />
        </div>
      </div>
    </Drawer>
  );
}
