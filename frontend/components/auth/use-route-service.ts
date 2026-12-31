"use client";

import { useCallback, useEffect, useState } from "react";

import { authMessage } from "@/components/auth/messages";
import { getRouteAuthService } from "@/lib/auth";
import type { RouteAuthService } from "@/lib/types";

/** Loads what a visitor may know about the service that sent them here. */
export function useRouteService(serviceId: string) {
  const [service, setService] = useState<RouteAuthService | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(() => {
    setError(null);
    if (!serviceId) {
      setError("This link is incomplete. Open the address of the service again.");
      return;
    }
    getRouteAuthService(serviceId)
      .then(setService)
      .catch((err) => setError(authMessage(err, "The server did not answer.")));
  }, [serviceId]);

  useEffect(load, [load]);

  return { service, error, load };
}
