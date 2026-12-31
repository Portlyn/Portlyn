"use client";

import { useState } from "react";

import { tunnelProblem } from "@/components/nodes/tunnel-problem";
import { LinkButton } from "@/components/ui/button";
import { TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";

/**
 * The first node or device turns the tunnel on. When the hub finds no address
 * that can work, the form asks for one and tries again.
 */
export function useTunnelSetup() {
  const [address, setAddress] = useState("");
  const [problem, setProblem] = useState<ReturnType<typeof tunnelProblem>>(null);

  /** Resolves to false when the tunnel needs something from the user first. */
  const withTunnel = async (action: () => Promise<void>) => {
    try {
      if (address.trim()) {
        await apiFetch("/api/v1/tunnel/settings", {
          method: "PATCH",
          body: JSON.stringify({ enabled: true, server_endpoint: address.trim() })
        });
      }
      await action();
      setProblem(null);
      setAddress("");
      return true;
    } catch (err) {
      const next = tunnelProblem(err);
      if (!next) throw err;
      setProblem(next);
      return false;
    }
  };

  const field =
    problem?.setting === "address" ? (
      <TextField
        label="Public address of this server"
        placeholder="203.0.113.9"
        value={address}
        onChange={setAddress}
        error={problem.text}
        autoCapitalize="none"
        spellCheck={false}
      />
    ) : problem ? (
      <Notice action={<LinkButton href="/settings?area=tunnel">Tunnel settings</LinkButton>}>{problem.text}.</Notice>
    ) : null;

  return { field, withTunnel };
}
