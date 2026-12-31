"use client";

import { useState } from "react";

import { browserOrigin, type UninstallMethod, uninstallCommand, uninstallMethodOf, uninstallMethods } from "@/components/nodes/machine-command";
import { Form, Segments } from "@/components/ui/field";
import { CopyLine } from "@/components/ui/notice";
import type { Node } from "@/lib/types";

export function UninstallCommand({ node }: { node: Node }) {
  const known = uninstallMethodOf(node.platform);
  const [chosen, setChosen] = useState<UninstallMethod>("script");
  return (
    <Form>
      <p>It is not connected. Remove the agent on the machine with:</p>
      {known ? null : (
        <div>
          <Segments label="System" value={chosen} onChange={setChosen} options={uninstallMethods} />
        </div>
      )}
      <CopyLine label="Copy command" value={uninstallCommand(known ?? chosen, browserOrigin())} />
    </Form>
  );
}
