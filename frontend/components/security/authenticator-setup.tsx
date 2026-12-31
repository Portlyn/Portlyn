"use client";

import { CodeForm } from "@/components/auth/code-form";
import { useAuthenticatorSetup } from "@/components/security/use-authenticator-setup";
import { LoadingRows } from "@/components/ui/empty";
import { CopyLine, LoadError } from "@/components/ui/notice";
import { useT } from "@/lib/language";
import styles from "./security.module.css";

export function AuthenticatorSetup({ onEnabled }: { onEnabled: (recoveryCodes: string[]) => void }) {
  const t = useT();
  const { setup, busy, error, start, enable } = useAuthenticatorSetup(onEnabled);
  if (!setup) {
    return error ? <LoadError message={error} onRetry={() => void start()} /> : <LoadingRows rows={4} />;
  }
  return (
    <div className={styles.setup}>
      <p>{t("app.scan")}</p>
      <img src={setup.qr} alt={t("app.qr")} width={200} height={200} />
      <CopyLine value={setup.secret} label={t("app.copyKey")} />
      <CodeForm
        length={6}
        label={t("code.label")}
        submitLabel={t("app.turnOn")}
        busy={busy === "enable"}
        error={error}
        autoFocus={false}
        onSubmit={enable}
      />
    </div>
  );
}
