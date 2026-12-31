"use client";

import { IconCloud, IconPencil, IconPlayerPause, IconPlayerPlay, IconPlugConnected, IconTrash } from "@tabler/icons-react";

import styles from "@/components/dns-providers/dns-providers.module.css";
import { ProviderForm, type ProviderRequest } from "@/components/dns-providers/provider-form";
import { providerTypes } from "@/components/dns-providers/providers";
import { InUseDialog } from "@/components/domains/in-use-dialog";
import { plural } from "@/components/domains/plural";
import { useLayer } from "@/lib/use-layer";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError, Notice } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { ApiError, apiFetch } from "@/lib/api";
import { formatRelative } from "@/lib/format";
import type { Certificate, DNSProvider } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "dns-provider-form";
const URL = "/api/v1/dns-providers";

function TestCell({ item }: { item: DNSProvider }) {
  if (!item.is_active) return <Status tone="off">Paused</Status>;
  if (item.last_test_status === "failed") {
    return (
      <Status tone="bad" title={item.last_test_error}>
        {item.last_test_error || "Failed"}
      </Status>
    );
  }
  return <span className="muted">{item.last_test_status ? `Passed ${formatRelative(item.last_tested_at)}` : "Not tested"}</span>;
}

export default function DNSProvidersPage() {
  const { data, error, reload } = useResource(
    () => Promise.all([apiFetch<DNSProvider[]>(URL), apiFetch<Certificate[]>("/api/v1/certificates")]),
    "The DNS providers could not be loaded."
  );
  const form = useLayer<DNSProvider>();
  const deletion = useLayer<DNSProvider>();
  const test = useLayer<{ name: string; error?: string }>();
  const { busy, run } = useAction();
  const [items, certificates] = data ?? [null, []];

  const usersOf = (item: DNSProvider | null) => certificates.filter((certificate) => certificate.dns_provider_id === item?.id).length;
  const inUse = usersOf(deletion.item);

  const columns: Column<DNSProvider>[] = [
    {
      key: "certificates",
      label: "Certificates",
      width: "140px",
      show: "tablet",
      render: (item) => usersOf(item) || <span className="muted">None</span>
    },
    { key: "test", label: "Last test", width: "minmax(150px, 1fr)", render: (item) => <TestCell item={item} /> }
  ];

  const save = async (payload: ProviderRequest) => {
    const saved = await run(
      () =>
        apiFetch(form.item ? `${URL}/${form.item.id}` : URL, {
          method: form.item ? "PATCH" : "POST",
          body: JSON.stringify(payload)
        }),
      "The DNS provider could not be saved."
    );
    if (saved) {
      form.close();
      await reload();
    }
  };

  const toggle = async (item: DNSProvider) => {
    await run(
      () => apiFetch(`${URL}/${item.id}`, { method: "PATCH", body: JSON.stringify({ is_active: !item.is_active }) }),
      "The DNS provider could not be changed."
    );
    await reload();
  };

  const check = async (item: DNSProvider) => {
    try {
      await apiFetch(`${URL}/${item.id}/test`, { method: "POST" });
      test.show({ name: item.name });
    } catch (err) {
      test.show({ name: item.name, error: err instanceof ApiError ? err.message : "The hub did not answer." });
    }
    await reload();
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
              sub:
                item.type === "route53" && !item.has_stored_secret
                  ? `${providerTypes.route53.label}, credentials of the server`
                  : providerTypes[item.type].label,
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
                  { label: "Test", icon: <IconPlugConnected />, onSelect: () => void check(item) },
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
          key={form.item?.id ?? "new"}
          id={FORM}
          item={form.item}
          taken={(items ?? []).filter((item) => item.id !== form.item?.id).map((item) => item.name)}
          onSubmit={(payload) => void save(payload)}
        />
      </Drawer>

      <Dialog open={test.open} onClose={test.close} title={`Test of ${test.item?.name}`} footer={<Button onClick={test.close}>Close</Button>}>
        {test.item?.error ? (
          <Notice>{test.item.error}</Notice>
        ) : (
          <div className={styles.result}>
            <Status tone="ok">Credentials are complete</Status>
            <p>The provider itself is only contacted when a certificate is requested.</p>
          </div>
        )}
      </Dialog>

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
