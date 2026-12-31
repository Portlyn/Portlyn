"use client";

import { useEffect, useState } from "react";

import { useTunnelSetup } from "@/components/nodes/tunnel-setup";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Form, Switch, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type { NodeEnrollmentTokenCreateResponse } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "add-node-form";
const empty = { name: "", ttl: "86400", several: false };

const lifetimes = [
  { value: "3600", label: "1 hour" },
  { value: "86400", label: "1 day" },
  { value: "604800", label: "7 days" },
  { value: "2592000", label: "30 days" }
];

export function AddNode({
  open,
  onClose,
  onCreated
}: {
  open: boolean;
  onClose: () => void;
  onCreated: (token: NodeEnrollmentTokenCreateResponse) => void;
}) {
  const [draft, setDraft] = useState(empty);
  const [checked, setChecked] = useState(false);
  const { busy, run } = useAction();
  const tunnel = useTunnelSetup();
  const name = draft.name.trim();
  const error = name.length < 2 ? "At least 2 characters" : null;

  useEffect(() => {
    if (open) {
      setDraft(empty);
      setChecked(false);
    }
  }, [open]);

  const submit = () => {
    if (error) {
      setChecked(true);
      return;
    }
    void run(
      () =>
        tunnel.withTunnel(async () => {
          const token = await apiFetch<NodeEnrollmentTokenCreateResponse>("/api/v1/node-enrollment-tokens", {
            method: "POST",
            body: JSON.stringify({ name, ttl_seconds: Number(draft.ttl), single_use: !draft.several })
          });
          onCreated(token);
        }),
      "The install command could not be created."
    );
  };

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title="Add node"
      footer={<DrawerButtons form={FORM} busy={busy} onCancel={onClose} submitLabel="Create" />}
    >
      <Form id={FORM} onSubmit={submit}>
        <TextField
          label="Name"
          placeholder="homeserver"
          value={draft.name}
          onChange={(value) => setDraft({ ...draft, name: value })}
          error={checked && error}
        />
        {tunnel.field}
        <Select
          label="Install within"
          value={draft.ttl}
          options={lifetimes}
          onChange={(ttl) => setDraft({ ...draft, ttl: ttl ?? empty.ttl })}
        />
        <Switch
          label="Use the command on several machines"
          hint={draft.several ? "Each node takes the hostname of its machine" : undefined}
          checked={draft.several}
          onChange={(several) => setDraft({ ...draft, several })}
        />
      </Form>
    </Drawer>
  );
}
