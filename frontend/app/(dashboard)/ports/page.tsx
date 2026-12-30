"use client";

import { Button, Drawer, Skeleton, Stack } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { notifications } from "@mantine/notifications";
import { useCallback, useEffect, useState } from "react";

import { AdminOnly } from "@/components/admin-only";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { EmptyState } from "@/components/empty-state";
import { ErrorState } from "@/components/error-state";
import { PageHeader } from "@/components/layout/page-header";
import { PortForm } from "@/components/ports/port-form";
import { PortTable } from "@/components/ports/port-table";
import { ApiError, apiFetch } from "@/lib/api";
import type { Node, PortForward, PortForwardPayload } from "@/lib/types";

const REFRESH_MS = 10_000;

function showError(err: unknown, fallback: string) {
  notifications.show({ color: "danger", message: err instanceof ApiError ? err.message : fallback });
}

export default function PortsPage() {
  const [items, setItems] = useState<PortForward[] | null>(null);
  const [nodes, setNodes] = useState<Node[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<PortForward | null>(null);
  const [toDelete, setToDelete] = useState<PortForward | null>(null);
  const [togglingID, setTogglingID] = useState<number | null>(null);
  const [isSaving, setIsSaving] = useState(false);
  const [drawerOpened, { open: openDrawer, close: closeDrawer }] = useDisclosure(false);

  const load = useCallback(async () => {
    try {
      const [forwards, nodeItems] = await Promise.all([
        apiFetch<PortForward[]>("/api/v1/port-forwards"),
        apiFetch<Node[]>("/api/v1/nodes")
      ]);
      setItems(forwards);
      setNodes(nodeItems);
      setError(null);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Unable to load ports.");
    }
  }, []);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => {
      if (!document.hidden) {
        void load();
      }
    }, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [load]);

  const openForm = (item: PortForward | null) => {
    setEditing(item);
    openDrawer();
  };

  const save = async (payload: PortForwardPayload) => {
    setIsSaving(true);
    try {
      await apiFetch<PortForward>(editing ? `/api/v1/port-forwards/${editing.id}` : "/api/v1/port-forwards", {
        method: editing ? "PATCH" : "POST",
        body: JSON.stringify(payload)
      });
      closeDrawer();
      await load();
    } catch (err) {
      showError(err, "Unable to save port.");
    } finally {
      setIsSaving(false);
    }
  };

  const toggle = async (item: PortForward, enabled: boolean) => {
    setTogglingID(item.id);
    try {
      await apiFetch<PortForward>(`/api/v1/port-forwards/${item.id}`, { method: "PATCH", body: JSON.stringify({ enabled }) });
      await load();
    } catch (err) {
      showError(err, "Unable to update port.");
    } finally {
      setTogglingID(null);
    }
  };

  const remove = async () => {
    if (!toDelete) return;
    setIsSaving(true);
    try {
      await apiFetch<void>(`/api/v1/port-forwards/${toDelete.id}`, { method: "DELETE" });
      setToDelete(null);
      await load();
    } catch (err) {
      showError(err, "Unable to delete port.");
    } finally {
      setIsSaving(false);
    }
  };

  return (
    <AdminOnly>
      <Stack gap="lg">
        <PageHeader action={<Button onClick={() => openForm(null)}>New Port</Button>} />

        {error ? <ErrorState title="Failed to load ports" message={error} onRetry={() => void load()} /> : null}

        {items === null ? (
          error ? null : <Skeleton height={160} />
        ) : items.length === 0 ? (
          <EmptyState title="No ports yet" description="Forward TCP or UDP ports to game servers, SSH or databases." />
        ) : (
          <PortTable
            items={items}
            togglingID={togglingID}
            onToggle={(item, enabled) => void toggle(item, enabled)}
            onEdit={openForm}
            onDelete={setToDelete}
          />
        )}

        <Drawer opened={drawerOpened} onClose={closeDrawer} title={editing ? "Edit port" : "New port"} position="right" size="lg">
          <PortForm key={editing?.id ?? "new"} item={editing} nodes={nodes} isSaving={isSaving} onSubmit={(payload) => void save(payload)} />
        </Drawer>

        <ConfirmDialog
          isOpen={Boolean(toDelete)}
          onClose={() => setToDelete(null)}
          onConfirm={remove}
          title="Delete port?"
          description={`${toDelete?.name || "This port"} is closed and active connections are dropped.`}
          isLoading={isSaving}
        />
      </Stack>
    </AdminOnly>
  );
}
