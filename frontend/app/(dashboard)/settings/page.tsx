"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { type ReactNode, Suspense } from "react";

import { useAuth } from "@/components/providers";
import { toAuthForm } from "@/components/settings/auth-form";
import { EmailCodesArea } from "@/components/settings/email-codes-area";
import { EmailServerArea } from "@/components/settings/email-server-area";
import { GeneralArea } from "@/components/settings/general-area";
import { HTTPSArea, toHTTPSForm } from "@/components/settings/https-area";
import { NetworkArea, toNetworkForm } from "@/components/settings/network-area";
import { SecurityArea } from "@/components/settings/security-area";
import styles from "@/components/settings/settings.module.css";
import { SignInArea } from "@/components/settings/sign-in-area";
import { SsoArea } from "@/components/settings/sso-area";
import { toTunnelForm, TunnelArea } from "@/components/settings/tunnel-area";
import { useSettingsForm } from "@/components/settings/use-settings-form";
import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type { SystemOverview } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

const areas = [
  { value: "general", label: "General" },
  { value: "https", label: "HTTPS" },
  { value: "sign-in", label: "Sign-in page" },
  { value: "sso", label: "Single sign-on" },
  { value: "codes", label: "Email codes" },
  { value: "email", label: "Email server" },
  { value: "network", label: "Network protection" },
  { value: "tunnel", label: "Tunnel for nodes" },
  { value: "security", label: "Security" }
] as const;

type Area = (typeof areas)[number]["value"];

const linkTo = (area: string) => `/settings?area=${area}`;

function Settings() {
  const { user } = useAuth();
  const router = useRouter();
  const wanted = useSearchParams().get("area");
  const area = areas.find((item) => item.value === wanted)?.value ?? "general";
  const auth = useSettingsForm("/api/v1/settings/auth", toAuthForm);
  const network = useSettingsForm("/api/v1/settings/network", toNetworkForm);
  const tunnel = useSettingsForm("/api/v1/tunnel/settings", toTunnelForm);
  const https = useSettingsForm("/api/v1/settings/https", toHTTPSForm);
  const overview = useResource(() => apiFetch<SystemOverview>("/api/v1/system/overview"), "The state of the system could not be loaded.");

  const source = area === "network" ? network : area === "tunnel" ? tunnel : area === "https" ? https : auth;
  const views: Record<Area, () => ReactNode> = {
    general: () => auth.loaded && <GeneralArea {...auth.loaded} overview={overview.data} />,
    https: () => https.loaded && <HTTPSArea {...https.loaded} />,
    "sign-in": () => auth.loaded && <SignInArea {...auth.loaded} />,
    sso: () => auth.loaded && <SsoArea {...auth.loaded} />,
    codes: () => auth.loaded && <EmailCodesArea {...auth.loaded} />,
    email: () => auth.loaded && <EmailServerArea {...auth.loaded} ownEmail={user?.email ?? ""} />,
    network: () => network.loaded && <NetworkArea {...network.loaded} />,
    tunnel: () => tunnel.loaded && <TunnelArea {...tunnel.loaded} />,
    security: () => auth.loaded && <SecurityArea {...auth.loaded} overview={overview.data} />
  };

  return (
    <div className={styles.layout}>
      <nav className={styles.nav} aria-label="Areas">
        {areas.map((item) => (
          <Link key={item.value} href={linkTo(item.value)} aria-current={item.value === area ? "page" : undefined}>
            {item.label}
          </Link>
        ))}
      </nav>
      <div className={styles.picker}>
        <Select
          label="Area"
          value={area}
          options={[...areas]}
          onChange={(next) => router.push(linkTo(next ?? "general"))}
        />
      </div>
      <PageStack>
        {source.error ? <LoadError message={source.error} onRetry={source.reload} /> : null}
        {views[area]() ??
          (source.error ? null : (
            <Panel>
              <LoadingRows rows={5} />
            </Panel>
          ))}
      </PageStack>
    </div>
  );
}

export default function SettingsPage() {
  return (
    <Suspense fallback={null}>
      <Settings />
    </Suspense>
  );
}
