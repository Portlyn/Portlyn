"use client";

import { useState } from "react";

import { parseSubnet, sharedTwice, splitList } from "@/components/nodes/nodes";
import { Button } from "@/components/ui/button";
import { Checkbox, Field } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { TagsField } from "@/components/ui/select";
import type { Node } from "@/lib/types";
import styles from "./networks-field.module.css";

/** Networks the machine is connected to are offered, others can be typed in. */
export function NetworksField({
  node,
  nodes,
  values,
  onChange
}: {
  node: Node;
  nodes: Node[];
  values: string[];
  onChange: (values: string[]) => void;
}) {
  const offered = splitList(node.local_networks);
  const others = values.filter((network) => !offered.includes(network));
  const [typing, setTyping] = useState(offered.length === 0 || others.length > 0);
  const doubled = sharedTwice(node, values, nodes);

  return (
    <>
      {offered.length > 0 ? (
        <Field label="Share with devices">
          {({ id }) => (
            <div id={id} className={styles.list}>
              {offered.map((network) => (
                <Checkbox
                  key={network}
                  label={<span className="mono">{network}</span>}
                  checked={values.includes(network)}
                  onChange={(checked) => onChange(checked ? [...values, network] : values.filter((item) => item !== network))}
                />
              ))}
              {typing ? null : (
                <div>
                  <Button variant="link" onClick={() => setTyping(true)}>
                    Other network
                  </Button>
                </div>
              )}
            </div>
          )}
        </Field>
      ) : null}
      {typing ? (
        <TagsField
          label={offered.length > 0 ? "Other networks" : "Networks to share with devices"}
          placeholder="192.168.1.0/24"
          values={others}
          onChange={(next) => onChange([...values.filter((network) => offered.includes(network)), ...next])}
          parse={parseSubnet}
        />
      ) : null}
      {doubled.map(({ network, others: names, first }) => (
        <Notice key={network} tone="warn">
          {names.join(", ")} already {names.length === 1 ? "shares" : "share"} {network}. Devices reach it only through {first}.
        </Notice>
      ))}
    </>
  );
}
