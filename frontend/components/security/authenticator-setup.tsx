"use client";

import { CodeForm } from "@/components/auth/code-form";
import { useAuthenticatorSetup } from "@/components/security/use-authenticator-setup";
import { LoadingRows } from "@/components/ui/empty";
import { CopyLine, LoadError } from "@/components/ui/notice";
import styles from "./security.module.css";

export function AuthenticatorSetup({ onEnabled }: { onEnabled: (recoveryCodes: string[]) => void }) {
  const { setup, busy, error, start, enable } = useAuthenticatorSetup(onEnabled);
  if (!setup) {
    return error ? <LoadError message={error} onRetry={() => void start()} /> : <LoadingRows rows={4} />;
  }
  return (
    <div className={styles.setup}>
      <p>Scan this with your authenticator app or enter the key, then type the code it shows.</p>
      <img src={setup.qr} alt="QR code for the authenticator app" width={200} height={200} />
      <CopyLine value={setup.secret} label="Copy key" />
      <CodeForm
        length={6}
        label="Code"
        submitLabel="Turn on"
        busy={busy === "enable"}
        error={error}
        autoFocus={false}
        onSubmit={enable}
      />
    </div>
  );
}
