"use client";

import { useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import type { StepFrame } from "@/components/setup/account-step";
import { DomainName } from "@/components/setup/domain-name";
import { DomainProgress } from "@/components/setup/domain-progress";
import { hostOf, knownDomain } from "@/components/setup/steps";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";
import type { DNSProvider, DNSProviderKind, Domain } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

/** The hub may already know its domain from the installation. Then this step only shows how far the certificate is. */
export function DomainStep({ frame, onDone }: { frame: StepFrame; onDone: () => void }) {
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<Domain[]>("/api/v1/domains"),
        apiFetch<{ frontend_base_url: string }>("/api/v1/settings/auth"),
        apiFetch<DNSProviderKind[]>("/api/v1/dns-providers/types"),
        apiFetch<DNSProvider[]>("/api/v1/dns-providers")
      ]),
    "The setup could not be loaded."
  );
  const [added, setAdded] = useState<Domain | null>(null);

  if (!data) {
    return (
      <AuthFrame {...frame} title="Your domain">
        {error ? <LoadError message={error} onRetry={reload} /> : <LoadingRows rows={3} />}
        {error ? (
          <Button variant="quiet" wide onClick={onDone}>
            Skip for now
          </Button>
        ) : null}
      </AuthFrame>
    );
  }
  const [domains, settings, kinds, providers] = data;
  const domain = added ?? knownDomain(domains, settings.frontend_base_url);
  if (domain) {
    return (
      <DomainProgress
        frame={frame}
        domain={domain}
        served={hostOf(settings.frontend_base_url) === domain.name}
        kinds={kinds}
        providers={providers}
        onDone={onDone}
      />
    );
  }
  return <DomainName frame={frame} kinds={kinds} providers={providers} onAdded={setAdded} onSkip={onDone} />;
}
