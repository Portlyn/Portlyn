"use client";

import { type ReactNode, useState } from "react";

import { LanguageSwitch } from "@/components/auth/language-switch";
import { authColors, defaultAuthUI, hasOwnLogo } from "@/lib/auth-ui";
import { useT } from "@/lib/language";
import type { AuthUISettings } from "@/lib/types";
import styles from "./auth.module.css";

export interface FrameLook {
  ui: AuthUISettings;
  /** Shown instead of the product logo, but not instead of an own logo from the settings. */
  icon?: ReactNode;
  /** Names the product at the bottom of pages that belong to a service. */
  branded?: boolean;
}

/** Logos on other hosts are blocked by the content security policy, then the standard one is shown. */
function Logo({ url, alt }: { url: string; alt: string }) {
  const [broken, setBroken] = useState<string | null>(null);
  return <img src={broken === url ? defaultAuthUI.logo_url : url} alt={alt} onError={() => setBroken(url)} />;
}

/** The page around everything that happens before the dashboard: signing in, errors and the first setup. */
export function AuthFrame({
  ui,
  icon,
  branded,
  title,
  note,
  progress,
  children
}: FrameLook & { title: ReactNode; note?: ReactNode; progress?: ReactNode; children?: ReactNode }) {
  return (
    <main className={styles.page} style={authColors(ui)}>
      <div className={styles.column}>
        {progress}
        <header className={styles.head}>
          <div className={styles.logo}>{icon && !hasOwnLogo(ui) ? icon : <Logo url={ui.logo_url} alt={ui.brand_name} />}</div>
          <h1>{title}</h1>
          {note ? <div className={styles.note}>{note}</div> : null}
        </header>
        {children}
      </div>
      <footer className={styles.foot}>
        {branded ? (
          <span>
            <Logo url={ui.logo_url} alt="" />
            {ui.brand_name}
          </span>
        ) : null}
        <LanguageSwitch />
      </footer>
    </main>
  );
}

export function Or() {
  const t = useT();
  return <div className={styles.or}>{t("signIn.or")}</div>;
}

export function Links({ children }: { children: ReactNode }) {
  return <div className={styles.links}>{children}</div>;
}

export function Spinner() {
  const t = useT();
  return <div className={styles.spinner} role="status" aria-label={t("action.loading")} />;
}
