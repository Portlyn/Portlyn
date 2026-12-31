"use client";

import { IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { rejectedAttempt } from "@/components/nodes/nodes";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Panel, PanelHead } from "@/components/ui/panel";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { formatDateTime, formatRelative } from "@/lib/format";
import type { NodeEnrollmentToken } from "@/lib/types";
import { useAction } from "@/lib/use-action";

function kindOf(token: NodeEnrollmentToken) {
  if (token.node_id) return "Installs the node again";
  return token.single_use ? "One node" : "Several nodes";
}

/** Install commands that would still let a new node in. */
export function OpenTokens({ tokens, reload }: { tokens: NodeEnrollmentToken[]; reload: () => Promise<void> }) {
  const [target, setTarget] = useState<NodeEnrollmentToken | null>(null);
  const [open, setOpen] = useState(false);
  const { busy, run } = useAction();

  const remove = async () => {
    if (!target) return;
    const done = await run(
      () => apiFetch(`/api/v1/node-enrollment-tokens/${target.id}`, { method: "DELETE" }),
      "The install command could not be deleted."
    );
    if (done) {
      setOpen(false);
      await reload();
    }
  };

  return (
    <>
      {tokens.length > 0 ? (
        <Panel>
          <PanelHead title="Open install commands" />
          <DataTable
            items={tokens}
            rowKey={(token) => token.id}
            main={(token) => ({ title: token.name, sub: rejectedAttempt(token) ?? kindOf(token) })}
            columns={[
              {
                key: "expires",
                label: "Expires",
                width: "minmax(110px, 1fr)",
                render: (token) => (
                  <span className="muted" title={formatDateTime(token.expires_at)}>
                    {formatRelative(token.expires_at)}
                  </span>
                )
              }
            ]}
            actions={(token) => (
              <Button
                variant="quiet"
                iconOnly
                aria-label={`Delete install command for ${token.name}`}
                onClick={() => {
                  setTarget(token);
                  setOpen(true);
                }}
              >
                <IconTrash />
              </Button>
            )}
            empty={null}
          />
        </Panel>
      ) : null}
      <ConfirmDialog
        open={open}
        onClose={() => setOpen(false)}
        onConfirm={() => void remove()}
        title={`Delete install command for ${target?.name}?`}
        busy={busy}
      >
        <p>It can no longer be used.</p>
      </ConfirmDialog>
    </>
  );
}
