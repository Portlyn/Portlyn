"use client";

import { useCallback, useEffect, useState } from "react";

import { authMessage } from "@/components/auth/messages";
import { getRouteAuthService } from "@/lib/auth";
import { languageReady, t, useT } from "@/lib/language";
import type { RouteAuthService } from "@/lib/types";

/** Loads what a visitor may know about the service that sent them here. */
export function useRouteService(serviceId: string) {
  const say = useT();
  const [service, setService] = useState<RouteAuthService | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(() => {
    setError(null);
    if (!serviceId) return;
    getRouteAuthService(serviceId)
      .then(setService)
      .catch(async (err) => {
        await languageReady();
        setError(authMessage(err, t("service.noAnswer")));
      });
  }, [serviceId]);

  useEffect(load, [load]);

  return { service, error: serviceId ? error : say("service.incompleteLink"), load };
}
