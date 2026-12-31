"use client";

import { IconPencil, IconTrash, IconWorld } from "@tabler/icons-react";
import { useState } from "react";

import { certificateFor, certificateState, expiryText } from "@/components/certificates/certificate-state";
import { CertificateStatus } from "@/components/certificates/certificate-status";
import { DomainForm, type DomainRequest } from "@/components/domains/domain-form";
import { InUseDialog } from "@/components/domains/in-use-dialog";
import { plural } from "@/components/domains/plural";
import { useLayer } from "@/lib/use-layer";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { SearchInput } from "@/components/ui/field";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { Certificate, DNSProvider, Domain, Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "domain-form";

function CertificateCell({ certificate }: { certificate?: Certificate }) {
  if (!certificate) {
    return <span className="muted">None</span>;
  }
  const { text, short } = expiryText(certificate);
  switch (certificateState(certificate)) {
    case "valid":
      return "Valid";
    case "soon":
      return <CertificateStatus certificate={certificate} text={`Expires ${text}`} short="Expires soon" />;
    default:
      return <CertificateStatus certificate={certificate} text={text} short={short} />;
  }
}

function subtitle(domain: Domain) {
  const allowed = domain.ip_allowlist?.length ?? 0;
  const blocked = domain.ip_blocklist?.length ?? 0;
  return [
    domain.provider,
    allowed ? plural(allowed, "allowed network") : "",
    blocked ? plural(blocked, "blocked network") : "",
    domain.notes
  ]
    .filter(Boolean)
    .join(", ");
}

export default function DomainsPage() {
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<Domain[]>("/api/v1/domains"),
        apiFetch<Service[]>("/api/v1/services"),
        apiFetch<Certificate[]>("/api/v1/certificates"),
        apiFetch<DNSProvider[]>("/api/v1/dns-providers")
      ]),
    "The domains could not be loaded.",
    30_000
  );
  const [query, setQuery] = useState("");
  const form = useLayer<Domain>();
  const deletion = useLayer<Domain>();
  const { busy, run } = useAction();
  const [items, services, certificates, providers] = data ?? [null, [], [], []];

  const servicesOf = (domain: Domain) => services.filter((service) => service.domain_id === domain.id).length;
  const usersOf = (domain: Domain | null) => {
    if (!domain) return "";
    const own = certificates.filter((certificate) => certificate.domain_id === domain.id).length;
    return [servicesOf(domain) ? plural(servicesOf(domain), "service") : "", own ? plural(own, "certificate") : ""]
      .filter(Boolean)
      .join(" and ");
  };
  const usedBy = usersOf(deletion.item);
  const search = query.trim().toLowerCase();
  const shown = items?.filter((item) => [item.name, item.provider, item.notes].some((value) => value.toLowerCase().includes(search)));

  const columns: Column<Domain>[] = [
    {
      key: "services",
      label: "Services",
      width: "140px",
      show: "tablet",
      render: (item) => servicesOf(item) || <span className="muted">None</span>
    },
    {
      key: "certificate",
      label: "Certificate",
      width: "minmax(150px, 1fr)",
      render: (item) => <CertificateCell certificate={certificateFor(item.name, certificates)} />
    }
  ];

  const save = async (payload: DomainRequest) => {
    const saved = await run(
      () =>
        apiFetch(form.item ? `/api/v1/domains/${form.item.id}` : "/api/v1/domains", {
          method: form.item ? "PATCH" : "POST",
          body: JSON.stringify(payload)
        }),
      "The domain could not be saved."
    );
    if (saved) {
      form.close();
      await reload();
    }
  };

  const remove = async () => {
    if (await run(() => apiFetch(`/api/v1/domains/${deletion.item?.id}`, { method: "DELETE" }), "The domain could not be deleted.")) {
      deletion.close();
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Domains">
          {items && items.length > 0 ? <SearchInput label="Search domains" value={query} onChange={setQuery} /> : null}
          <Button variant="primary" onClick={() => form.show(null)} disabled={!items}>
            New domain
          </Button>
        </PanelHead>
        {shown ? (
          <DataTable
            section="domains"
            items={shown}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: item.name,
              sub: subtitle(item),
              icon: (
                <IconTile>
                  <IconWorld />
                </IconTile>
              ),
              onClick: () => form.show(item)
            })}
            columns={columns}
            actions={(item) => (
              <RowMenu
                label={`Actions for ${item.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => form.show(item) },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => deletion.show(item) }
                ]}
              />
            )}
            empty={search ? "Nothing found." : "Add the domain your services should be reachable at."}
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <Drawer
        open={form.open}
        onClose={form.close}
        title={form.item?.name ?? "New domain"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel={form.item ? "Save" : "Create"} />}
        source={{ section: "domains", id: form.item?.id }}
      >
        <DomainForm
          key={form.item?.id ?? "new"}
          id={FORM}
          item={form.item}
          taken={(items ?? []).filter((item) => item.id !== form.item?.id).map((item) => item.name)}
          providers={providers}
          onSubmit={(payload) => void save(payload)}
        />
      </Drawer>

      <InUseDialog open={deletion.open && usedBy !== ""} onClose={deletion.close} name={deletion.item?.name} usedBy={usedBy} />
      <ConfirmDialog
        open={deletion.open && usedBy === ""}
        onClose={deletion.close}
        onConfirm={() => void remove()}
        title={`Delete ${deletion.item?.name}?`}
        busy={busy}
      />
    </PageStack>
  );
}
