"use client";

import { AlertDialog } from "@base-ui/react/alert-dialog";
import { Dialog as BaseDialog } from "@base-ui/react/dialog";
import { IconX } from "@tabler/icons-react";
import type { ReactNode } from "react";

import { FromFile } from "@/components/setup-file/from-file";
import lock from "@/components/setup-file/setup-file.module.css";
import { Button } from "@/components/ui/button";
import { cx } from "@/lib/cx";
import { useT } from "@/lib/language";
import { fileOf, type SetupSection, useSetupFile } from "@/lib/setup-file";
import styles from "./dialog.module.css";

interface LayerProps {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  children: ReactNode;
  /** Buttons at the bottom. Submit a form from here with `form` and `type="submit"`. */
  footer?: ReactNode;
  /** Stays open when someone clicks next to it, for secrets that are shown only once. */
  sticky?: boolean;
}

function Layer({ open, onClose, title, children, footer, sticky, className }: LayerProps & { className: string }) {
  const t = useT();
  return (
    <BaseDialog.Root open={open} disablePointerDismissal={sticky} onOpenChange={(next) => (next ? undefined : onClose())}>
      <BaseDialog.Portal>
        <BaseDialog.Backdrop className={styles.backdrop} />
        <BaseDialog.Popup className={className}>
          <div className={styles.head}>
            <BaseDialog.Title>{title}</BaseDialog.Title>
            <BaseDialog.Close render={<Button variant="quiet" iconOnly aria-label={t("action.close")} />}>
              <IconX />
            </BaseDialog.Close>
          </div>
          <div className={styles.body}>{children}</div>
          {footer ? <div className={styles.foot}>{footer}</div> : null}
        </BaseDialog.Popup>
      </BaseDialog.Portal>
    </BaseDialog.Root>
  );
}

/** For short messages and results. Forms belong in a `Drawer`. */
export function Dialog(props: LayerProps) {
  return <Layer {...props} className={styles.dialog} />;
}

export function Drawer({
  roomy,
  source,
  ...props
}: LayerProps & {
  roomy?: boolean;
  /** What the form edits. It is locked when that comes from the setup file. */
  source?: { section: SetupSection; id?: number };
}) {
  const t = useT();
  const className = cx(styles.drawer, roomy && styles.roomy);
  const setup = useSetupFile(source?.id !== undefined);
  if (!source || !fileOf(setup, source.section, source.id)) {
    return <Layer {...props} className={className} />;
  }
  return (
    <Layer {...props} className={className} footer={<Button onClick={props.onClose}>{t("action.close")}</Button>}>
      <FromFile {...source} />
      <fieldset disabled className={lock.fields}>
        {props.children}
      </fieldset>
    </Layer>
  );
}

/** The usual footer of a drawer that holds a form with the id `form`. */
export function DrawerButtons({
  form,
  busy,
  onCancel,
  submitLabel
}: {
  form: string;
  busy?: boolean;
  onCancel: () => void;
  submitLabel?: string;
}) {
  const t = useT();
  return (
    <>
      <Button onClick={onCancel}>{t("action.cancel")}</Button>
      <Button variant="primary" type="submit" form={form} busy={busy}>
        {submitLabel ?? t("action.save")}
      </Button>
    </>
  );
}

export function ConfirmDialog({
  open,
  onClose,
  onConfirm,
  title,
  children,
  confirmLabel,
  busy
}: {
  open: boolean;
  onClose: () => void;
  onConfirm: () => void;
  title: ReactNode;
  children?: ReactNode;
  confirmLabel?: string;
  busy?: boolean;
}) {
  const t = useT();
  return (
    <AlertDialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <AlertDialog.Portal>
        <AlertDialog.Backdrop className={styles.backdrop} />
        <AlertDialog.Popup className={styles.dialog}>
          <div className={styles.head}>
            <AlertDialog.Title>{title}</AlertDialog.Title>
          </div>
          {children ? <div className={styles.body}>{children}</div> : null}
          <div className={styles.foot}>
            <Button onClick={onClose}>{t("action.cancel")}</Button>
            <Button variant="danger" busy={busy} onClick={onConfirm}>
              {confirmLabel ?? t("action.delete")}
            </Button>
          </div>
        </AlertDialog.Popup>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  );
}
