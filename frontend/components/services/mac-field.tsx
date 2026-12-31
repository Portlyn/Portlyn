"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/field";
import { ApiError, apiFetch } from "@/lib/api";
import type { WakeAnswer } from "@/lib/types";

export function MACField({
  value,
  onChange,
  host,
  nodeID,
  error
}: {
  value: string;
  onChange: (value: string) => void;
  host: string;
  nodeID: string | null;
  error?: string | false;
}) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");

  const find = async () => {
    setBusy(true);
    setProblem("");
    try {
      const query = new URLSearchParams({ host: host.trim(), ...(nodeID ? { node_id: nodeID } : {}) });
      const { mac, same_network } = await apiFetch<WakeAnswer>(`/api/v1/mac-address?${query}`);
      if (mac) onChange(mac);
      else setProblem(same_network ? "Not found, is the machine on?" : `${host.trim()} is not in the same network`);
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "The search failed");
    } finally {
      setBusy(false);
    }
  };

  return (
    <TextField
      label="Wake up by MAC address"
      placeholder="Never asleep"
      value={value}
      onChange={(next) => {
        setProblem("");
        onChange(next);
      }}
      error={problem || error}
      action={
        <Button variant="link" busy={busy} disabled={!host.trim()} onClick={() => void find()}>
          Find
        </Button>
      }
      autoCapitalize="none"
      spellCheck={false}
      mono
    />
  );
}
