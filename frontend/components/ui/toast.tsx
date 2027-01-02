"use client";

import { Toast } from "@base-ui/react/toast";
import { IconX } from "@tabler/icons-react";
import type { ReactNode } from "react";

import { ApiError } from "@/lib/api";
import { sentence } from "@/lib/format";
import { hasText, speaksEnglish, t, useT } from "@/lib/language";
import styles from "./toast.module.css";

const manager = Toast.createToastManager();

function textOf(err: ApiError, fallback: string) {
  const key = `error.${err.code}`;
  if (speaksEnglish()) return sentence(err.message);
  return hasText(key) ? t(key) : fallback;
}

export const toast = {
  success(message: string) {
    manager.add({ description: message, type: "success", timeout: 4000 });
  },
  /** Shows the message of the API when there is one, otherwise the fallback. */
  error(err: unknown, fallback: string) {
    const message = err instanceof ApiError ? textOf(err, fallback) : fallback;
    manager.add({ description: message, type: "error", timeout: 9000, priority: "high" });
  }
};

export function ToastProvider({ children }: { children: ReactNode }) {
  return (
    <Toast.Provider toastManager={manager}>
      {children}
      <Toast.Portal>
        <Toast.Viewport className={styles.viewport}>
          <ToastList />
        </Toast.Viewport>
      </Toast.Portal>
    </Toast.Provider>
  );
}

function ToastList() {
  const { toasts } = Toast.useToastManager();
  const t = useT();
  return toasts.map((item) => (
    <Toast.Root key={item.id} toast={item} className={styles.toast}>
      <Toast.Description className={styles.text} />
      <Toast.Close className={styles.close} aria-label={t("action.dismiss")}>
        <IconX />
      </Toast.Close>
    </Toast.Root>
  ));
}
