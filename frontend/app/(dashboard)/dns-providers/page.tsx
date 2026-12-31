"use client";

import { IconCloud, IconPencil, IconPlayerPause, IconPlayerPlay, IconPlugConnected, IconTrash } from "@tabler/icons-react";
import { useSearchParams } from "next/navigation";
import { Suspense, useEffect, useRef } from "react";

import { ProviderForm } from "@/components/dns-providers/provider-form";
import { ZonesDialog } from "@/components/dns-providers/zones-dialog";
import { InUseDialog } from "@/components/domains/in-use-dialog";
import { plural } from "@/components/domains/plural";
import { useLayer } from "@/lib/use-layer";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { Certificate, DNSProvider, DNSProviderKind, DNSProviderPayload, Domain, DomainDNS } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "dns-provider-form";
const URL = "/api/v1/dns-providers";

function TestCell({ item }: { item: DNSProvider }) {
  if (!item.is_active) return <Status tone="off">Paused</Status>;
  switch (item.last_test_status) {
    case "ok":
      return <Status tone="ok">Works</Status>;
    case "failed":
      return (
        <Status tone="bad" title={item.last_test_error}>
          Refused
        </Status>
      );
    case "unreachable":
      return <Status tone="warn">Does not answer</Status>;
    default:
      return <Status tone="wait">Not tested</Status>;
  }
}

function DNSProviders() {
  const params = useSearchParams();
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<DNSProvider[]>(URL),
        apiFetch<Certificate[]>("/api/v1/certificates"),
        apiFetch<DNSProviderKind[]>(`${URL}/types`),
        apiFetch<Domain[]>("/api/v1/domains")
      ]),
    "The DNS providers could not be loaded."
  );
  const dns = useResource(() => apiFetch<DomainDNS[]>("/api/v1/domains/dns"), "The records could not be checked.");
  const suggested = dns.data?.find((item) => !item.dns_provider_id && item.suggested_provider_type)?.suggested_provider_type;
  const form = useLayer<DNSProvider>();
  const deletion = useLayer<DNSProvider>();
  const result = useLayer<DNSProvider>();
  const { busy, run } = useAction();
  const [items, certificates, kinds, domains] = data ?? [null, [], [], []];

  // Other pages link here with ?new=cloudflare or ?id=3.
  const followed = useRef(false);
  useEffect(() => {
    if (!items || followed.current) return;
    followed.current = true;
    const wanted = items.find((item) => String(item.id) === params.get("id"));
    if (wanted || params.has("new")) form.show(wanted ?? null);
  }, [items, params, form.show]);

  const label = (item: DNSProvider) => kinds.find((kind) => kind.type === item.type)?.label ?? item.type;
  const usersOf = (item: DNSProvider | null) => certificates.filter((certificate) => certificate.dns_provider_id === item?.id).length;
  const inUse = usersOf(deletion.item);

  const columns: Column<DNSProvider>[] = [
    {
      key: "zones",
      label: "Domains",
      width: "minmax(0, 1.4fr)",
      show: "tablet",
      render: (item) => item.zones.join(", ") || <span className="muted">Not listed</span>
    },
    { key: "test", label: "Status", width: "150px", render: (item) => <TestCell item={item} /> }
  ];

  const save = async (payload: DNSProviderPayload) => {
    let saved: DNSProvider | undefined;
    const done = await run(async () => {
      saved = await apiFetch<DNSProvider>(form.item ? `${URL}/${form.item.id}` : URL, {
        method: form.item ? "PATCH" : "POST",
        body: JSON.stringify(payload)
      });
    }, "The DNS provider could not be saved.");
    if (!done || !saved) return;
    await reload();
    if (saved.is_active && (saved.last_test_status === "failed" || saved.last_test_status === "unreachable")) {
      form.show(saved);
      return;
    }
    form.close();
    if (payload.config) result.show(saved);
  };

  const toggle = async (item: DNSProvider) => {
    await run(
      () => apiFetch(`${URL}/${item.id}`, { method: "PATCH", body: JSON.stringify({ is_active: !item.is_active }) }),
      "The DNS provider could not be changed."
    );
    await reload();
  };

  const check = async (item: DNSProvider) => {
    let status: Pick<DNSProvider, "zones"> & { status: DNSProvider["last_test_status"]; error: string } | undefined;
    await run(async () => {
      status = await apiFetch(`${URL}/${item.id}/test`, { method: "POST" });
    }, "The DNS provider could not be tested.");
    await reload();
    if (!status) return;
    const tested = { ...item, zones: status.zones, last_test_status: status.status, last_test_error: status.error };
    (status.status === "ok" || status.status === "unverified" ? result : form).show(tested);
  };

  const remove = async () => {
    if (await run(() => apiFetch(`${URL}/${deletion.item?.id}`, { method: "DELETE" }), "The DNS provider could not be deleted.")) {
      deletion.close();
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="DNS providers">
          <Button variant="primary" onClick={() => form.show(null)} disabled={!items}>
            New DNS provider
          </Button>
        </PanelHead>
        {items ? (
          <DataTable
            section="dns_providers"
            items={items}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: item.name,
              sub: item.type === "route53" && !item.has_stored_secret ? `${label(item)}, credentials of the server` : label(item),
              icon: (
                <IconTile>
                  <IconCloud />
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
                  { label: "Test", icon: <IconPlugConnected />, disabled: busy, onSelect: () => void check(item) },
                  {
                    label: item.is_active ? "Pause" : "Resume",
                    icon: item.is_active ? <IconPlayerPause /> : <IconPlayerPlay />,
                    onSelect: () => void toggle(item)
                  },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => deletion.show(item) }
                ]}
              />
            )}
            empty="Needed for wildcard certificates and for servers that are not reachable from the internet."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <Drawer
        open={form.open}
        onClose={form.close}
        title={form.item?.name ?? "New DNS provider"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel={form.item ? "Save" : "Create"} />}
        source={{ section: "dns_providers", id: form.item?.id }}
      >
        <ProviderForm
          key={`${form.item?.id ?? "new"} ${form.item?.last_tested_at} ${kinds.length}`}
          id={FORM}
          item={form.item}
          kinds={kinds}
          initialType={params.get("new") || suggested}
          taken={(items ?? []).filter((item) => item.id !== form.item?.id).map((item) => item.name)}
          onSubmit={(payload) => void save(payload)}
        />
      </Drawer>

      <ZonesDialog open={result.open} onClose={result.close} provider={result.item} domains={domains} onAdded={reload} />
      <InUseDialog
        open={deletion.open && inUse > 0}
        onClose={deletion.close}
        name={deletion.item?.name}
        usedBy={plural(inUse, "certificate")}
      />
      <ConfirmDialog
        open={deletion.open && inUse === 0}
        onClose={deletion.close}
        onConfirm={() => void remove()}
        title={`Delete ${deletion.item?.name}?`}
        busy={busy}
      />
    </PageStack>
  );
}

export default function DNSProvidersPage() {
  return (
    <Suspense fallback={null}>
      <DNSProviders />
    </Suspense>
  );
}
