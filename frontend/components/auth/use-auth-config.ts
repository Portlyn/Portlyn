"use client";

import { useEffect, useState } from "react";

import { getAuthConfig } from "@/lib/auth";
import { mergeAuthUI } from "@/lib/auth-ui";
import type { AuthConfigResponse } from "@/lib/types";

const standard: AuthConfigResponse = {
  oidc_enabled: false,
  oidc_label: "SSO",
  otp_enabled: false,
  local_login_disabled: false,
  passkeys_here: true,
  ui: mergeAuthUI()
};

/** The sign-in settings of this server. Null until they are known, the defaults when they cannot be loaded. */
export function useAuthConfig() {
  const [config, setConfig] = useState<AuthConfigResponse | null>(null);
  useEffect(() => {
    getAuthConfig()
      .then((loaded) => setConfig({ ...loaded, ui: mergeAuthUI(loaded.ui) }))
      .catch(() => setConfig(standard));
  }, []);
  return config;
}
