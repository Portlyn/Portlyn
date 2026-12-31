"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Form, TextField } from "@/components/ui/field";
import { parseIPAddress, publicAddressOf } from "@/lib/addresses";
import { apiFetch } from "@/lib/api";
import { useAction } from "@/lib/use-action";

export function saveOwnAddresses(addresses: string[]) {
  return apiFetch("/api/v1/settings/https", { method: "PATCH", body: JSON.stringify({ public_addresses: addresses }) });
}

/** Asked only when the hub cannot find out its address by itself. */
export function OwnAddress({ onSaved, large }: { onSaved: () => Promise<unknown>; large?: boolean }) {
  const [value, setValue] = useState(() => publicAddressOf(window.location.hostname));
  const [checked, setChecked] = useState(false);
  const { busy, run } = useAction();
  const valid = !("error" in parseIPAddress(value));

  const submit = async () => {
    setChecked(true);
    if (valid && (await run(() => saveOwnAddresses([value.trim()]), "The address could not be saved."))) {
      await onSaved();
    }
  };

  return (
    <Form onSubmit={() => void submit()}>
      <TextField
        label="Public address of this server"
        placeholder="203.0.113.5"
        value={value}
        onChange={setValue}
        error={checked && !valid && "An address such as 203.0.113.5"}
        autoComplete="off"
        large={large}
      />
      <div>
        <Button type="submit" busy={busy}>
          Save address
        </Button>
      </div>
    </Form>
  );
}
