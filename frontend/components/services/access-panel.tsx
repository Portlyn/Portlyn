"use client";

import { usePlaceNames } from "@/components/access/use-known-places";
import { Button } from "@/components/ui/button";
import { type Fact, Facts, Panel, PanelHead } from "@/components/ui/panel";
import { countryName } from "@/lib/countries";
import { operatorName } from "@/lib/limits";
import { placeName } from "@/lib/places";
import { effectiveSource, inheritedGroup, memberNames, whoOf } from "@/lib/service-access";
import type { Service } from "@/lib/types";
import { CertificateNotice } from "./certificate-notice";
import { hoursText } from "./hours-fields";
import styles from "./services.module.css";

function Lines({ items }: { items: string[] }) {
  return (
    <span className={styles.lines}>
      {items.map((item) => (
        <span key={item}>{item}</span>
      ))}
    </span>
  );
}

const whoLong = {
  public: "Anyone, without signing in",
  account: "Everyone with an account",
  pin: "People who know the PIN",
  email: "People with a code by email",
  certificate: "Devices with a certificate"
};

export function AccessPanel({ service, groupNames, onEdit }: { service: Service; groupNames: Map<number, string>; onEdit?: () => void }) {
  const source = effectiveSource(service);
  const who = whoOf(source);
  const beside = who !== "certificate" && who !== "public" && source.config?.client_cert;
  const group = inheritedGroup(service)?.name;
  const mails = source.config?.allowed_emails?.length ? source.config.allowed_emails : [source.config?.allowed_email_domain ?? ""].filter(Boolean);
  const { ip_allowlist, ip_blocklist, allowed_countries, blocked_countries, blocked_asns, access_windows } = service;
  const names = usePlaceNames(blocked_asns ?? []);
  const operators = names.operators;
  const named = (values: string[]) => values.map((value) => placeName(value, names));
  const items: Fact[] = [
    ["Who", `${who === "members" ? memberNames(source, groupNames).join(", ") || "Nobody" : whoLong[who]}${group ? `, set in ${group}` : ""}`],
    source.method === "oidc_only" && ["Sign in", "Only through single sign-on"],
    who === "certificate" && source.mode === "restricted" && ["Groups", memberNames(source, groupNames).join(", ") || "Nobody"],
    Boolean(beside) && ["Device certificate", beside === "required" ? "Needed as well" : "Replaces the sign-in"],
    who === "email" && ["Addresses", mails.length ? <Lines key="mails" items={mails} /> : "Any"],
    ["Networks", ip_allowlist?.length ? <Lines key="networks" items={named(ip_allowlist)} /> : "Any"],
    ip_blocklist?.length > 0 && ["Blocked networks", <Lines key="blocked" items={named(ip_blocklist)} />],
    ["Countries", allowed_countries?.length ? allowed_countries.map(countryName).join(", ") : "Any"],
    blocked_countries?.length > 0 && ["Blocked countries", blocked_countries.map(countryName).join(", ")],
    blocked_asns?.length > 0 && [
      "Blocked operators",
      <Lines key="operators" items={blocked_asns.map((asn) => operatorName(asn, operators.get(asn)))} />
    ],
    ["Hours", access_windows?.length ? <Lines key="hours" items={access_windows.map(hoursText)} /> : "Always"],
    Boolean(service.stays_open) && ["Lockdown", "Stays open"],
    Boolean(service.access_message) && ["Message", service.access_message]
  ];
  return (
    <Panel>
      <PanelHead title="Access">
        {onEdit ? <Button onClick={onEdit}>Edit</Button> : null}
      </PanelHead>
      {who === "certificate" || beside ? <CertificateNotice serviceID={service.id} /> : null}
      <Facts items={items} />
    </Panel>
  );
}
