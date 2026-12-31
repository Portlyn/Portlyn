"use client";

import { nameState, openNames } from "@/components/domains/name-state";
import { OwnAddress } from "@/components/domains/own-address";
import { useRecords } from "@/components/domains/use-records";
import { Button, LinkButton } from "@/components/ui/button";
import { CopyLine } from "@/components/ui/notice";
import { Status } from "@/components/ui/status";
import type { DNSProviderKind, DomainDNS } from "@/lib/types";
import styles from "./domains.module.css";

/** Where the names of a domain lead, and the records that are still missing. */
export function DomainRecords({ dns, kinds, onChanged }: { dns: DomainDNS; kinds: DNSProviderKind[]; onChanged: () => Promise<unknown> }) {
  const records = useRecords(onChanged);
  const open = openNames(dns);
  const used = dns.names.some((item) => item.needed);
  const suggested = kinds.find((kind) => kind.type === dns.suggested_provider_type);
  const missing = open.filter((item) => item.state === "missing").map((item) => item.name);
  const elsewhere = open.filter((item) => item.state !== "missing").map((item) => item.name);

  return (
    <div className={styles.section}>
      <div className={styles.names}>
        {dns.names.map((item) => {
          const state = nameState(item.state, item.addresses);
          const lines = open.includes(item) ? dns.records.filter((record) => record.name === item.name) : [];
          return (
            <div key={item.name} className={styles.name}>
              <div>
                <strong>{item.name}</strong>
                <Status tone={used && !item.needed && state.tone === "bad" ? "off" : state.tone}>{state.text}</Status>
              </div>
              {lines.map((record) => (
                <div key={record.type} className={styles.record}>
                  {record.type}
                  <CopyLine value={record.value} label={`Copy the ${record.type} record of ${record.name}`} />
                </div>
              ))}
            </div>
          );
        })}
      </div>
      {open.length > 0 && dns.records.length === 0 ? <OwnAddress onSaved={onChanged} /> : null}
      {open.length > 0 && dns.records.length > 0 ? (
        <div className={styles.actions}>
          {dns.creates_records && missing.length > 0 ? (
            <Button variant="primary" busy={records.busy} onClick={() => void records.create({ domainID: dns.domain_id, names: missing }, false)}>
              {missing.length > 1 ? "Create the records" : "Create the record"}
            </Button>
          ) : null}
          {dns.creates_records
            ? elsewhere.map((name) => (
                <Button key={name} busy={records.busy} onClick={() => void records.create({ domainID: dns.domain_id, names: [name] }, true)}>
                  Point {name} here
                </Button>
              ))
            : null}
          {!dns.dns_provider_id && suggested ? <LinkButton href={`/dns-providers?new=${suggested.type}`}>Connect {suggested.label}</LinkButton> : null}
        </div>
      ) : null}
      {records.dialog}
    </div>
  );
}
