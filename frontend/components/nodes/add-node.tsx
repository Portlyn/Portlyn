"use client";

import { useEffect, useState } from "react";

import { InstallDialog } from "@/components/nodes/install-dialog";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Form, Switch, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type { Node, NodeEnrollmentTokenCreateResponse } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "add-node-form";
const empty = { name: "", ttl: "86400", several: false };

const lifetimes = [
  { value: "3600", label: "1 hour" },
  { value: "86400", label: "1 day" },
  { value: "604800", label: "7 days" },
  { value: "2592000", label: "30 days" }
];

/** Asks for a name, then shows the command and waits until the node reports back. */
export function AddNode({
  open,
  nodes,
  onClose,
  reload
}: {
  open: boolean;
  nodes: Node[];
  onClose: () => void;
  reload: () => Promise<void>;
}) {
  const [draft, setDraft] = useState(empty);
  const [checked, setChecked] = useState(false);
  const [created, setCreated] = useState<NodeEnrollmentTokenCreateResponse | null>(null);
  const [showCommand, setShowCommand] = useState(false);
  const { busy, run } = useAction();
  const name = draft.name.trim();
  const error = name.length < 2 ? "At least 2 characters" : null;
  const connected = created ? nodes.find((node) => node.enrollment_token_id === created.id) : undefined;
  const waiting = showCommand && !connected;

  useEffect(() => {
    if (open) {
      setDraft(empty);
      setChecked(false);
    }
  }, [open]);

  useEffect(() => {
    if (!waiting) return;
    const timer = window.setInterval(() => void reload(), 3000);
    return () => window.clearInterval(timer);
  }, [reload, waiting]);

  const submit = async () => {
    if (error) {
      setChecked(true);
      return;
    }
    const done = await run(async () => {
      setCreated(
        await apiFetch<NodeEnrollmentTokenCreateResponse>("/api/v1/node-enrollment-tokens", {
          method: "POST",
          body: JSON.stringify({ name, ttl_seconds: Number(draft.ttl), single_use: !draft.several })
        })
      );
    }, "The install command could not be created.");
    if (done) {
      onClose();
      setShowCommand(true);
      await reload();
    }
  };

  return (
    <>
      <Drawer
        open={open}
        onClose={onClose}
        title="Add node"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={onClose} submitLabel="Create" />}
      >
        <Form id={FORM} onSubmit={() => void submit()}>
          <TextField
            label="Name"
            placeholder="homeserver"
            value={draft.name}
            onChange={(value) => setDraft({ ...draft, name: value })}
            error={checked && error}
          />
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
      <InstallDialog open={showCommand} token={created} connected={connected} onClose={() => setShowCommand(false)} />
    </>
  );
}
