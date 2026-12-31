"use client";

import { useEffect, useMemo, useState } from "react";

import { getAuthConfig } from "@/lib/auth";
import { type LocalUI, mergeAuthUI } from "@/lib/auth-ui";
import { languageReady, useSpeech } from "@/lib/language";
import type { AuthConfigResponse } from "@/lib/types";

const standard: AuthConfigResponse = {
  providers: [],
  otp_enabled: false,
  local_login_disabled: false,
  passkeys_here: true,
  ui: mergeAuthUI()
};

/** The sign-in settings of this server. Null until they and the language are known, the defaults when they cannot be loaded. */
export function useAuthConfig() {
  const { language } = useSpeech();
  const [config, setConfig] = useState<AuthConfigResponse | null>(null);
  useEffect(() => {
    getAuthConfig()
      .then((loaded) => ({ ...loaded, ui: mergeAuthUI(loaded.ui) }))
      .catch(() => standard)
      .then(async (loaded) => {
        await languageReady();
        setConfig(loaded);
      });
  }, []);
  return useMemo(() => config && { ...config, ui: { ...config.ui, own: config.texts?.[language] } as LocalUI }, [config, language]);
}
