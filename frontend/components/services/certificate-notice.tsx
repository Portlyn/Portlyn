"use client";

import { CERTIFICATES, type DeviceCertificate, throughProxy } from "@/components/device-certificates/device-certificates";
import { LinkButton } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";
import type { AccessLogEntry } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

/** Says why nobody gets in with a certificate. */
export function CertificateNotice({ serviceID }: { serviceID: number }) {
  const { data } = useResource(
    () =>
      Promise.all([
        apiFetch<{ items: AccessLogEntry[] }>(`/api/v1/access-logs?service_id=${serviceID}&limit=20`),
        apiFetch<DeviceCertificate[]>(CERTIFICATES)
      ]),
    "The certificates could not be loaded.",
    30_000
  );
  if (!data) return null;
  const [requests, certificates] = data;
  if (throughProxy(requests.items)) {
    return <Notice tone="warn">Requests come through another proxy that ends the encryption. Device certificates do not get past it.</Notice>;
  }
  if (!certificates.some((item) => item.status === "active")) {
    return (
      <Notice tone="warn" action={<LinkButton href="/device-certificates">Create one</LinkButton>}>
        No device has a certificate yet.
      </Notice>
    );
  }
  return null;
}
