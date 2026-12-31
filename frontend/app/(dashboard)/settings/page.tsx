"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { type ReactNode, Suspense } from "react";

import { useAuth } from "@/components/providers";
import { SettingsFromFile } from "@/components/setup-file/from-file";
import { type Area, areaHref, areas } from "@/components/settings/areas";
import { toAuthForm } from "@/components/settings/auth-form";
import { EmailCodesArea } from "@/components/settings/email-codes-area";
import { EmailServerArea } from "@/components/settings/email-server-area";
import { GeneralArea } from "@/components/settings/general-area";
import { HTTPSArea, toHTTPSForm } from "@/components/settings/https-area";
import { NetworkArea, toNetworkForm } from "@/components/settings/network-area";
import { RequestLogArea, toRequestLogForm } from "@/components/settings/request-log-area";
import { SecurityArea } from "@/components/settings/security-area";
import styles from "@/components/settings/settings.module.css";
import { SignInArea } from "@/components/settings/sign-in-area";
import { SsoArea } from "@/components/settings/sso-area";
import { DevicesArea, toDevicesForm } from "@/components/settings/devices-area";
import { TunnelArea, toTunnelForm } from "@/components/settings/tunnel-area";
import { useSettingsForm } from "@/components/settings/use-settings-form";
import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type { SystemOverview, TunnelSettings } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

function Settings() {
  const { user } = useAuth();
  const router = useRouter();
  const wanted = useSearchParams().get("area");
  const area = areas.find((item) => item.value === wanted)?.value ?? "general";
  const auth = useSettingsForm("/api/v1/settings/auth", toAuthForm);
  const network = useSettingsForm("/api/v1/settings/network", toNetworkForm);
  const requests = useSettingsForm("/api/v1/settings/request-log", toRequestLogForm);
  const tunnel = useSettingsForm("/api/v1/tunnel/settings", toTunnelAreaForm);
  const https = useSettingsForm("/api/v1/settings/https", toHTTPSForm);
  const overview = useResource(() => apiFetch<SystemOverview>("/api/v1/system/overview"), "The state of the system could not be loaded.");

  const forms: Partial<Record<Area, { error: string | null; reload: () => Promise<void> }>> = { network, requests, tunnel, https };
  const source = forms[area] ?? auth;
  const views: Record<Area, () => ReactNode> = {
    general: () => auth.loaded && <GeneralArea {...auth.loaded} overview={overview.data} />,
    https: () => https.loaded && <HTTPSArea {...https.loaded} />,
    "sign-in": () => auth.loaded && <SignInArea {...auth.loaded} />,
    sso: () => auth.loaded && <SsoArea {...auth.loaded} />,
    codes: () => auth.loaded && <EmailCodesArea {...auth.loaded} />,
    email: () => auth.loaded && <EmailServerArea {...auth.loaded} ownEmail={user?.email ?? ""} />,
    network: () => network.loaded && <NetworkArea {...network.loaded} />,
    tunnel: () =>
      tunnel.loaded && (
        <>
          <TunnelArea {...tunnel.loaded} />
          <DevicesArea {...tunnel.loaded} />
        </>
      ),
    requests: () => requests.loaded && <RequestLogArea {...requests.loaded} />,
    security: () => auth.loaded && <SecurityArea {...auth.loaded} overview={overview.data} />
  };

  return (
    <div className={styles.layout}>
      <nav className={styles.nav} aria-label="Areas">
        {areas.map((item) => (
          <Link key={item.value} href={areaHref(item.value)} aria-current={item.value === area ? "page" : undefined}>
            {item.label}
          </Link>
        ))}
      </nav>
      <div className={styles.picker}>
        <Select
          label="Area"
          value={area}
          options={[...areas]}
          onChange={(next) => router.push(areaHref(next ?? "general"))}
        />
      </div>
      <PageStack>
        <SettingsFromFile />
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

const toTunnelAreaForm = (settings: TunnelSettings) => ({ ...toTunnelForm(settings), ...toDevicesForm(settings) });

export default function SettingsPage() {
  return (
    <Suspense fallback={null}>
      <Settings />
    </Suspense>
  );
}
