import { type ReactNode, useId } from "react";

import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/field";
import { Panel, PanelBody, PanelFoot, PanelHead } from "@/components/ui/panel";
import { cx } from "@/lib/cx";
import styles from "./settings.module.css";

/** A panel with a form and its own save button. `aside` stands next to the form. */
export function AreaPanel({
  title,
  busy,
  onSave,
  aside,
  children
}: {
  title: string;
  busy: boolean;
  onSave: () => void;
  aside?: ReactNode;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <Panel className={styles.area}>
      <PanelHead title={title} />
      <PanelBody>
        <div className={cx(styles.body, aside !== undefined && styles.withAside)}>
          <Form id={id} onSubmit={onSave}>
            {children}
          </Form>
          {aside}
        </div>
      </PanelBody>
      <PanelFoot>
        <span />
        <Button variant="primary" type="submit" form={id} busy={busy}>
          Save
        </Button>
      </PanelFoot>
    </Panel>
  );
}

export function FieldGroup({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <fieldset className={styles.group}>
      <legend>{title}</legend>
      {action}
      {children}
    </fieldset>
  );
}
