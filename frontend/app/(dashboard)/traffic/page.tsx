"use client";

import { useState } from "react";

import { CountryList, PortList, ServiceList } from "@/components/traffic/lists";
import { MonthPanel } from "@/components/traffic/month";
import { RefusedAddresses } from "@/components/traffic/refused-addresses";
import { TrafficView, useTraffic } from "@/components/traffic/traffic-panel";
import { Columns, PageStack } from "@/components/ui/panel";
import type { Period } from "@/lib/traffic";

export default function TrafficPage() {
  const [period, setPeriod] = useState<Period>("1");
  const { data, error, reload } = useTraffic(period);
  return (
    <PageStack>
      <TrafficView traffic={data} error={error} reload={reload} period={period} onPeriod={setPeriod} />
      {data ? (
        <Columns
          aside={
            <>
              {data.month ? <MonthPanel month={data.month} /> : null}
              <CountryList items={data.countries ?? []} />
            </>
          }
        >
          <ServiceList items={data.services ?? []} />
          {data.ports?.length ? <PortList items={data.ports} /> : null}
          <RefusedAddresses period={period} />
        </Columns>
      ) : null}
    </PageStack>
  );
}
