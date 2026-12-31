"use client";

import { IconPencil, IconTrash, IconWorld } from "@tabler/icons-react";
import { useSearchParams } from "next/navigation";
import { Suspense, useEffect, useRef, useState } from "react";

import { certificateFor, certificateState, expiryText } from "@/components/certificates/certificate-state";
import { CertificateStatus } from "@/components/certificates/certificate-status";
import { DomainDrawer } from "@/components/domains/domain-drawer";
import { domainUse } from "@/components/domains/domain-use";
import styles from "@/components/domains/domains.module.css";
import { InUseDialog } from "@/components/domains/in-use-dialog";
import { nameState } from "@/components/domains/name-state";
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
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { Certificate, DNSProvider, DNSProviderKind, Domain, DomainDNS, DomainPayload, Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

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

function DNSCell({ dns, loaded }: { dns: DomainDNS | undefined; loaded: boolean }) {
  if (!dns) {
    return <span className="muted">{loaded ? "Local name" : "Checking"}</span>;
  }
  const { tone, text, short } = nameState(dns.state, dns.addresses);
  return (
    <Status tone={tone}>
      <span className={styles.long}>{text}</span>
      {short ? <span className={styles.short}>{short}</span> : null}
    </Status>
  );
}

function subtitle(domain: Domain, provider: string | undefined) {
  const allowed = domain.ip_allowlist?.length ?? 0;
  const blocked = domain.ip_blocklist?.length ?? 0;
  return [
    provider,
    allowed ? plural(allowed, "allowed network") : "",
    blocked ? plural(blocked, "blocked network") : "",
    domain.notes
  ]
    .filter(Boolean)
    .join(", ");
}

function Domains() {
  const params = useSearchParams();
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<Domain[]>("/api/v1/domains"),
        apiFetch<Service[]>("/api/v1/services"),
        apiFetch<Certificate[]>("/api/v1/certificates"),
        apiFetch<DNSProvider[]>("/api/v1/dns-providers"),
        apiFetch<DNSProviderKind[]>("/api/v1/dns-providers/types")
      ]),
    "The domains could not be loaded.",
    30_000
  );
  // The name servers of the domains may take a moment, the list does not wait for them.
  const dns = useResource(() => apiFetch<DomainDNS[]>("/api/v1/domains/dns"), "The DNS records could not be checked.", 30_000);
  const [query, setQuery] = useState("");
  const drawer = useLayer<Domain>();
  const [editing, setEditing] = useState(false);
  const deletion = useLayer<Domain>();
  const { busy, run } = useAction();
  const [items, services, certificates, providers, kinds] = data ?? [null, [], [], [], []];
  const current = drawer.item && (items?.find((item) => item.id === drawer.item?.id) ?? drawer.item);
  const dnsOf = (domain: Domain | null) => dns.data?.find((item) => item.domain_id === domain?.id);
  const providerOf = (domain: Domain) => providers.find((item) => item.id === (dnsOf(domain)?.dns_provider_id ?? domain.dns_provider_id))?.name;

  const show = (domain: Domain | null, edit = false) => {
    setEditing(edit);
    drawer.show(domain);
  };

  // Failed certificates link here with ?id=3, the first steps with ?new.
  const followed = useRef(false);
  useEffect(() => {
    if (!items || followed.current) return;
    followed.current = true;
    const wanted = items.find((item) => String(item.id) === params.get("id"));
    if (wanted) drawer.show(wanted);
    if (params.has("new")) {
      drawer.show(null);
      window.history.replaceState(null, "", window.location.pathname);
    }
  }, [items, params, drawer.show]);

  const servicesOf = (domain: Domain) => services.filter((service) => service.domain_id === domain.id).length;
  const { usedBy, goesAlong } = domainUse(deletion.item, services, certificates);
  const search = query.trim().toLowerCase();
  const shown = items?.filter((item) => [item.name, providerOf(item) ?? "", item.notes].some((value) => value.toLowerCase().includes(search)));

  const columns: Column<Domain>[] = [
    {
      key: "dns",
      label: "DNS",
      width: "minmax(150px, 1.2fr)",
      render: (item) => <DNSCell dns={dnsOf(item)} loaded={dns.data !== null || dns.error !== null} />
    },
    {
      key: "services",
      label: "Services",
      width: "110px",
      show: "desktop",
      render: (item) => servicesOf(item) || <span className="muted">None</span>
    },
    {
      key: "certificate",
      label: "Certificate",
      width: "minmax(150px, 1fr)",
      show: "tablet",
      render: (item) => <CertificateCell certificate={certificateFor(item.name, certificates)} />
    }
  ];

  const refresh = () => Promise.all([reload(), run(async () => dns.setData(await apiFetch<DomainDNS[]>("/api/v1/domains/dns?fresh=true")), "The DNS records could not be checked.")]);

  const save = async (payload: DomainPayload) => {
    let saved: Domain | undefined;
    const done = await run(async () => {
      saved = await apiFetch<Domain>(current ? `/api/v1/domains/${current.id}` : "/api/v1/domains", {
        method: current ? "PATCH" : "POST",
        body: JSON.stringify(payload)
      });
    }, "The domain could not be saved.");
    if (!done || !saved) return;
    await refresh();
    show(saved);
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
          <Button variant="primary" onClick={() => show(null)} disabled={!items}>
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
              sub: subtitle(item, providerOf(item)),
              icon: (
                <IconTile>
                  <IconWorld />
                </IconTile>
              ),
              onClick: () => show(item)
            })}
            columns={columns}
            actions={(item) => (
              <RowMenu
                label={`Actions for ${item.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => show(item, true) },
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

      <DomainDrawer
        open={drawer.open && !deletion.open}
        onClose={drawer.close}
        editing={editing}
        onEdit={setEditing}
        domain={current}
        dns={dnsOf(current)}
        dnsLoaded={dns.data !== null || dns.error !== null}
        kinds={kinds}
        taken={(items ?? []).filter((item) => item.id !== current?.id).map((item) => item.name)}
        providers={providers}
        services={current ? servicesOf(current) : 0}
        certificate={<CertificateCell certificate={current ? certificateFor(current.name, certificates) : undefined} />}
        busy={busy}
        onSave={(payload) => void save(payload)}
        onChanged={refresh}
      />

      <InUseDialog open={deletion.open && usedBy !== ""} onClose={deletion.close} name={deletion.item?.name} usedBy={usedBy} />
      <ConfirmDialog
        open={deletion.open && usedBy === ""}
        onClose={deletion.close}
        onConfirm={() => void remove()}
        title={`Delete ${deletion.item?.name}?`}
        busy={busy}
      >
        {goesAlong ? <p>{goesAlong} will be deleted too.</p> : null}
      </ConfirmDialog>
    </PageStack>
  );
}

export default function DomainsPage() {
  return (
    <Suspense fallback={null}>
      <Domains />
    </Suspense>
  );
}
