"use client";

import { useRef, useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { useSubmit } from "@/components/auth/use-submit";
import type { StepFrame } from "@/components/setup/account-step";
import { Button } from "@/components/ui/button";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import styles from "./setup.module.css";

const providers = [
  { value: "cloudflare", label: "Cloudflare" },
  { value: "hetzner", label: "Hetzner" },
  { value: "digitalocean", label: "DigitalOcean" }
];

const post = (path: string, body: unknown) => apiFetch<{ id: number }>(path, { method: "POST", body: JSON.stringify(body) });

export function DomainStep({ frame, onDone }: { frame: StepFrame; onDone: () => void }) {
  const { busy, error, run } = useSubmit();
  const [name, setName] = useState("");
  const [provider, setProvider] = useState("cloudflare");
  const [token, setToken] = useState("");
  const [checked, setChecked] = useState(false);
  const [requested, setRequested] = useState<string | null>(null);
  /** What an earlier attempt already created, so trying again does not create it twice. */
  const created = useRef(new Map<string, number>());

  const once = async (key: string, create: () => Promise<{ id: number }>) => {
    const known = created.current.get(key);
    if (known) {
      return known;
    }
    const { id } = await create();
    created.current.set(key, id);
    return id;
  };

  const save = async () => {
    const domain = name.trim();
    const secret = token.trim();
    const providerId = await once(`provider ${provider} ${secret}`, () =>
      post("/api/v1/dns-providers", {
        name: `${provider} (setup)`,
        type: provider,
        config: { [provider === "hetzner" ? "dns_api_token" : "api_token"]: secret }
      })
    );
    const domainId = await once(`domain ${domain}`, () =>
      post("/api/v1/domains", { name: domain, type: domain.split(".").length > 2 ? "subdomain" : "root" })
    );
    await post("/api/v1/certificates", {
      domain_id: domainId,
      type: "single",
      challenge_type: "dns-01",
      issuer: "letsencrypt_prod",
      dns_provider_id: providerId,
      primary_domain: domain,
      is_auto_renew: true
    });
    setRequested(domain);
  };

  if (requested) {
    return (
      <AuthFrame {...frame} title="Certificate requested">
        <div className={styles.text}>
          <p>Once it is there, set this and restart Portlyn. The dashboard then opens at https://{requested}</p>
          <CopyLine value={`FRONTEND_BASE_URL=https://${requested}`} />
        </div>
        <Button variant="primary" wide onClick={onDone}>
          Open dashboard
        </Button>
      </AuthFrame>
    );
  }

  const submit = () => {
    if (!name.trim() || !token.trim()) {
      setChecked(true);
      return;
    }
    void run("save", save, "The domain could not be set up.");
  };

  return (
    <AuthFrame {...frame} title="Add your domain">
      <Form onSubmit={submit}>
        <TextField
          label="Domain"
          placeholder="portlyn.example.com"
          value={name}
          onChange={setName}
          error={checked && !name.trim() && "Enter a domain"}
          large
        />
        <Select label="DNS provider" value={provider} onChange={(value) => setProvider(value ?? "cloudflare")} options={providers} />
        <PasswordField
          label="API token"
          autoComplete="off"
          hint="Needs permission to edit the DNS records of this domain"
          value={token}
          onChange={setToken}
          error={checked && !token.trim() && "Enter the API token"}
          large
        />
        {error ? <Notice>{error}</Notice> : null}
        <Button type="submit" variant="primary" wide busy={busy !== null}>
          Get certificate
        </Button>
        <Button variant="quiet" wide disabled={busy !== null} onClick={onDone}>
          Skip for now
        </Button>
      </Form>
    </AuthFrame>
  );
}
