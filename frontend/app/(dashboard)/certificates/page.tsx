"use client";

import { IconCertificate, IconRefresh, IconRotateClockwise, IconTrash } from "@tabler/icons-react";
import Link from "next/link";
import { useState } from "react";

import { type CertificateAction, renewal } from "@/components/certificates/certificate-actions";
import { CertificateDrawer, type DrawerMode } from "@/components/certificates/certificate-drawer";
import {
  byUrgency,
  type CertificateState,
  certificateState,
  certificateTitle,
  expiryText,
  issuerName,
  otherNames,
  servicesUsing
} from "@/components/certificates/certificate-state";
import { CertificateStatus } from "@/components/certificates/certificate-status";
import styles from "@/components/certificates/certificates.module.css";
import type { PemPayload } from "@/components/certificates/import-form";
import { plural } from "@/components/domains/plural";
import { useLayer } from "@/components/domains/use-layer";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { SearchInput } from "@/components/ui/field";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { type Column, DataTable } from "@/components/ui/table";
import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { Certificate, CertificatePayload, DNSProvider, Domain, Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const URL = "/api/v1/certificates";

const filters: Record<string, { label: string; states: CertificateState[] }> = {
  problem: { label: "Failed or expired", states: ["failed", "expired"] },
  soon: { label: "Expiring soon", states: ["soon"] },
  waiting: { label: "Requested", states: ["waiting"] },
  valid: { label: "Valid", states: ["valid"] }
};

const columns: Column<Certificate>[] = [
  { key: "issuer", label: "Issuer", width: "minmax(0, 1fr)", show: "tablet", render: issuerName },
  {
    key: "expires",
    label: "Expires",
    width: "minmax(150px, 1.4fr)",
    render: (item) => {
      const { text, short } = expiryText(item);
      return certificateState(item) === "valid" ? (
        <span className="muted">{text}</span>
      ) : (
        <CertificateStatus certificate={item} text={text} short={short} />
      );
    }
  }
];

export default function CertificatesPage() {
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<Certificate[]>(URL),
        apiFetch<Domain[]>("/api/v1/domains"),
        apiFetch<DNSProvider[]>("/api/v1/dns-providers"),
        apiFetch<Service[]>("/api/v1/services")
      ]),
    "The certificates could not be loaded.",
    15_000
  );
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<string | null>(null);
  const drawer = useLayer<Certificate>();
  const [mode, setMode] = useState<DrawerMode>("details");
  const deletion = useLayer<Certificate>();
  const { busy, run } = useAction();
  const [items, domains, providers, services] = data ?? [null, [], [], []];
  const current = drawer.item && (items?.find((item) => item.id === drawer.item?.id) ?? drawer.item);

  const search = query.trim().toLowerCase();
  const shown = items
    ?.filter((item) => !filter || filters[filter].states.includes(certificateState(item)))
    .filter((item) =>
      [certificateTitle(item), ...otherNames(item), item.domain?.name ?? "", item.last_error].some((value) =>
        value.toLowerCase().includes(search)
      )
    )
    .sort(byUrgency());

  const openDrawer = (item: Certificate | null) => {
    setMode("details");
    drawer.show(item);
  };

  const subtitle = (item: Certificate) => {
    const users = servicesUsing(item, services).length;
    return users > 0 ? `Used by ${plural(users, "service")}` : otherNames(item).join(", ") || "Not used by a service";
  };

  const save = async (payload: CertificatePayload) => {
    const saved = await run(async () => {
      const result = await apiFetch<Certificate>(current ? `${URL}/${current.id}` : URL, {
        method: current ? "PATCH" : "POST",
        body: JSON.stringify(payload)
      });
      // A new certificate always starts with automatic renewal, whatever was sent.
      if (result.is_auto_renew !== payload.is_auto_renew) {
        await apiFetch(`${URL}/${result.id}`, { method: "PATCH", body: JSON.stringify({ is_auto_renew: payload.is_auto_renew }) });
      }
    }, "The certificate could not be saved.");
    if (saved) {
      await reload();
    }
    return saved;
  };

  const importPem = async (certificate: Certificate, payload: PemPayload) => {
    const done = await run(
      () => apiFetch(`${URL}/${certificate.id}/import-pem`, { method: "POST", body: JSON.stringify(payload) }),
      "The certificate could not be imported."
    );
    if (done) {
      await reload();
    }
    return done;
  };

  const operate = async (certificate: Certificate, action: CertificateAction) => {
    const name = certificateTitle(certificate);
    const failure = action === "sync-status" ? `${name} has a problem.` : `${name} could not be renewed.`;
    await run(async () => {
      const result = await apiFetch<Certificate>(`${URL}/${certificate.id}/${action}`, { method: "POST" });
      if (result.status === "failed") {
        // An open drawer shows the whole error, a toast would only cover its buttons.
        if (drawer.open) return;
        throw new Error(result.last_error);
      }
      toast.success(`${name} is valid until ${formatDateTime(result.expires_at)}.`);
    }, failure);
    await reload();
  };

  const remove = async () => {
    if (await run(() => apiFetch(`${URL}/${deletion.item?.id}`, { method: "DELETE" }), "The certificate could not be deleted.")) {
      deletion.close();
      drawer.close();
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Certificates">
          {items && items.length > 0 ? (
            <div className={styles.filters}>
              <SearchInput label="Search certificates" value={query} onChange={setQuery} />
              <Select
                bare
                label="State"
                value={filter}
                onChange={setFilter}
                clearLabel="All"
                options={Object.entries(filters).map(([value, { label }]) => ({ value, label }))}
              />
            </div>
          ) : null}
          <Button variant="primary" onClick={() => openDrawer(null)} disabled={domains.length === 0}>
            New certificate
          </Button>
        </PanelHead>
        {shown ? (
          <DataTable
            items={shown}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: certificateTitle(item),
              sub: subtitle(item),
              icon: (
                <IconTile>
                  <IconCertificate />
                </IconTile>
              ),
              onClick: () => openDrawer(item)
            })}
            columns={columns}
            actions={(item) => (
              <RowMenu
                label={`Actions for ${certificateTitle(item)}`}
                entries={[
                  {
                    label: renewal(item).label,
                    icon: <IconRotateClockwise />,
                    disabled: busy,
                    onSelect: () => void operate(item, renewal(item).action)
                  },
                  { label: "Check status", icon: <IconRefresh />, disabled: busy, onSelect: () => void operate(item, "sync-status") },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => deletion.show(item) }
                ]}
              />
            )}
            empty={
              items?.length ? (
                "Nothing found."
              ) : domains.length ? (
                "No certificates yet."
              ) : (
                <>
                  A certificate needs a domain. <Link href="/domains">Add a domain</Link>
                </>
              )
            }
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <CertificateDrawer
        open={drawer.open && !deletion.open}
        onClose={drawer.close}
        mode={mode}
        onMode={setMode}
        certificate={current}
        domains={domains}
        providers={providers}
        services={services}
        busy={busy}
        onSave={save}
        onImport={importPem}
        onAction={(certificate, action) => void operate(certificate, action)}
        onDelete={deletion.show}
      />
      <ConfirmDialog
        open={deletion.open}
        onClose={deletion.close}
        onConfirm={() => void remove()}
        title={`Delete the certificate for ${deletion.item ? certificateTitle(deletion.item) : ""}?`}
        busy={busy}
      />
    </PageStack>
  );
}
