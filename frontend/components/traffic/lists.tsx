import type { CSSProperties } from "react";

import { AppIcon } from "@/components/ui/app-icon";
import { EmptyRow } from "@/components/ui/empty";
import { Panel, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { countryName } from "@/lib/countries";
import { formatNumber } from "@/lib/format";
import { formatBytes } from "@/lib/port-forwards";
import type { TrafficTarget } from "@/lib/traffic";
import styles from "./traffic.module.css";

const columnsFor = (requests: string): Column<TrafficTarget>[] => [
  { key: "requests", label: requests, width: "100px", align: "end", show: "all", render: (item) => formatNumber(item.requests) },
  { key: "refused", label: "Refused", width: "80px", align: "end", show: "tablet", render: (item) => formatNumber(item.refused) },
  { key: "errors", label: "Failed", width: "80px", align: "end", show: "tablet", render: (item) => formatNumber(item.errors) },
  { key: "bytes", label: "Volume", width: "90px", align: "end", show: "tablet", render: (item) => formatBytes(item.bytes) }
];

export function ServiceList({ items }: { items: TrafficTarget[] }) {
  return (
    <Panel>
      <PanelHead title="Services" />
      <DataTable
        items={items}
        rowKey={(item) => item.id ?? item.name}
        main={(item) => ({ title: item.name, icon: <AppIcon hints={[item.name]} />, href: `/services/detail?id=${item.id}` })}
        columns={columnsFor("Requests")}
        empty="No requests."
      />
    </Panel>
  );
}

export function PortList({ items }: { items: TrafficTarget[] }) {
  return (
    <Panel>
      <PanelHead title="Ports" />
      <DataTable
        items={items}
        rowKey={(item) => item.id ?? item.name}
        main={(item) => ({ title: item.name, icon: <AppIcon hints={[item.name]} />, href: "/ports" })}
        columns={columnsFor("Connections").filter((column) => column.key !== "errors")}
        empty="No connections."
      />
    </Panel>
  );
}

export function CountryList({ items }: { items: TrafficTarget[] }) {
  const most = Math.max(1, ...items.map((item) => item.requests));
  return (
    <Panel>
      <PanelHead title="Countries" />
      {items.length === 0 ? <EmptyRow>No country is known.</EmptyRow> : null}
      {items.map((item) => (
        <div key={item.name} className={styles.country} style={{ "--share": item.requests / most } as CSSProperties}>
          <span>{countryName(item.name)}</span>
          <span>
            {formatNumber(item.requests)}
            {item.refused > 0 ? `, ${formatNumber(item.refused)} refused` : ""}
          </span>
        </div>
      ))}
    </Panel>
  );
}
