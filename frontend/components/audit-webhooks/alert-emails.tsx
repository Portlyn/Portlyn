"use client";

import { useState } from "react";

import { Button, LinkButton } from "@/components/ui/button";
import { Form } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelBody, PanelHead } from "@/components/ui/panel";
import { TagsField } from "@/components/ui/select";
import { toast } from "@/components/ui/toast";
import type { TagParseResult } from "@/lib/access-rules";
import { apiFetch } from "@/lib/api";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "alert-emails";

interface AlertSettings {
  emails: string[];
  email_ready: boolean;
}

function parseEmail(raw: string): TagParseResult {
  const value = raw.trim().toLowerCase();
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value) ? { value } : { error: `${raw.trim()} is not an email address` };
}

/** Who gets an email when something stops working. */
export function AlertEmails() {
  const { data, error, reload, setData } = useResource(
    () => apiFetch<AlertSettings>("/api/v1/settings/alerts"),
    "The recipients could not be loaded."
  );
  const [draft, setDraft] = useState<string[] | null>(null);
  const { busy, run } = useAction();
  if (!data) return error ? <LoadError message={error} onRetry={reload} /> : null;

  const emails = draft ?? data.emails;
  const save = async () => {
    await run(async () => {
      setData(await apiFetch<AlertSettings>("/api/v1/settings/alerts", { method: "PATCH", body: JSON.stringify({ emails }) }));
      setDraft(null);
      toast.success("Saved.");
    }, "The recipients could not be saved.");
  };
  const test = () =>
    run(async () => {
      await apiFetch("/api/v1/settings/alerts/test", { method: "POST" });
      toast.success("Sent.");
    }, "The test message could not be sent.");

  return (
    <Panel>
      <PanelHead title="Email">
        {!data.email_ready ? (
          <LinkButton href="/settings?area=email">Set up email server</LinkButton>
        ) : (
          <>
            <Button busy={busy} disabled={data.emails.length === 0 || draft !== null} onClick={() => void test()}>
              Send test
            </Button>
            <Button variant="primary" type="submit" form={FORM} busy={busy} disabled={draft === null}>
              Save
            </Button>
          </>
        )}
      </PanelHead>
      {data.email_ready ? (
        <PanelBody>
          <Form id={FORM} onSubmit={() => void save()}>
            <TagsField label="Send outages to" placeholder="lena@example.com" values={emails} onChange={setDraft} parse={parseEmail} />
          </Form>
        </PanelBody>
      ) : null}
    </Panel>
  );
}
