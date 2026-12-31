"use client";

import { IconCertificate, IconRotateClockwise, IconTrash, IconUpload } from "@tabler/icons-react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Suspense, useEffect, useRef, useState } from "react";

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
import type { PemPayload } from "@/components/certificates/pem";
import { plural } from "@/components/domains/plural";
import { useLayer } from "@/lib/use-layer";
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
import { apiFetch } from "@/lib/api";
import type { Certificate, CertificatePayload, DNSProvider, Domain, DomainDNS, Service } from "@/lib/types";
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

function Certificates() {
  const params = useSearchParams();
  const [waiting, setWaiting] = useState(false);
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<Certificate[]>(URL),
        apiFetch<Domain[]>("/api/v1/domains"),
        apiFetch<DNSProvider[]>("/api/v1/dns-providers"),
        apiFetch<Service[]>("/api/v1/services")
      ]),
    "The certificates could not be loaded.",
    waiting ? 2_000 : 15_000
  );
  const dns = useResource(() => apiFetch<DomainDNS[]>("/api/v1/domains/dns"), "The records could not be checked.");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<string | null>(null);
  const drawer = useLayer<Certificate>();
  const [mode, setMode] = useState<DrawerMode>("details");
  const deletion = useLayer<Certificate>();
  const { busy, run } = useAction();
  const [items, domains, providers, services] = data ?? [null, [], [], []];
  useEffect(() => {
    if (items) setWaiting(items.some((item) => certificateState(item) === "waiting"));
  }, [items]);
  const current = drawer.item && (items?.find((item) => item.id === drawer.item?.id) ?? drawer.item);

  // The overview links here with ?id=3.
  const followed = useRef(false);
  useEffect(() => {
    if (!items || followed.current) return;
    followed.current = true;
    const wanted = items.find((item) => String(item.id) === params.get("id"));
    if (wanted) drawer.show(wanted);
  }, [items, params, drawer.show]);

  const search = query.trim().toLowerCase();
  const shown = items
    ?.filter((item) => !filter || filters[filter].states.includes(certificateState(item)))
    .filter((item) =>
      [certificateTitle(item), ...otherNames(item), item.domain?.name ?? "", item.last_error].some((value) =>
        value.toLowerCase().includes(search)
      )
    )
    .sort(byUrgency());

  const openDrawer = (item: Certificate | null, next: DrawerMode = "details") => {
    setMode(next);
    drawer.show(item);
  };

  const subtitle = (item: Certificate) => {
    const users = servicesUsing(item, services).length;
    return users > 0 ? `Used by ${plural(users, "service")}` : otherNames(item).join(", ") || "Not used by a service";
  };

  const refresh = () => Promise.all([reload(), dns.reload()]);

  const save = async (payload: CertificatePayload) => {
    const { names, ...rest } = payload;
    // The hub expects the wildcard of a certificate first.
    const sorted = [...names].sort((a, b) => Number(b.startsWith("*.")) - Number(a.startsWith("*.")));
    const type = sorted[0].startsWith("*.") ? "wildcard" : sorted.length > 1 ? "multi_san" : "single";
    const saved = await run(
      () =>
        current
          ? apiFetch(`${URL}/${current.id}`, { method: "PATCH", body: JSON.stringify({ ...rest, type, primary_domain: sorted[0], sans: sorted.slice(1) }) })
          : apiFetch(URL, { method: "POST", body: JSON.stringify({ ...rest, names: sorted }) }),
      "The certificate could not be saved."
    );
    if (saved) {
      await reload();
    }
    return saved;
  };

  const importPem = async (payload: PemPayload) => {
    const done = await run(
      () => apiFetch(current ? `${URL}/${current.id}/import-pem` : `${URL}/import`, { method: "POST", body: JSON.stringify(payload) }),
      "The certificate could not be imported."
    );
    if (done) {
      await reload();
    }
    return done;
  };

  const renew = async (certificate: Certificate) => {
    const action = certificate.status === "failed" ? "retry" : "renew";
    await run(() => apiFetch(`${URL}/${certificate.id}/${action}`, { method: "POST" }), "The certificate could not be requested.");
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
          <Button onClick={() => openDrawer(null, "import")} disabled={domains.length === 0}>
            Import
          </Button>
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
                  item.imported
                    ? { label: "Replace the file", icon: <IconUpload />, onSelect: () => openDrawer(item, "import") }
                    : {
                        label: item.status === "failed" ? "Try again" : "Renew",
                        icon: <IconRotateClockwise />,
                        disabled: busy || certificateState(item) === "waiting",
                        onSelect: () => void renew(item)
                      },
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
        dns={dns.data ?? []}
        providers={providers}
        services={services}
        busy={busy}
        onSave={save}
        onImport={importPem}
        onRenew={(certificate) => void renew(certificate)}
        onDelete={deletion.show}
        onChanged={refresh}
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

export default function CertificatesPage() {
  return (
    <Suspense fallback={null}>
      <Certificates />
    </Suspense>
  );
}
