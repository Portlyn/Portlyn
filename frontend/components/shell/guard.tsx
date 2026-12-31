"use client";

import { usePathname, useRouter } from "next/navigation";
import { type ReactNode, useEffect } from "react";

import { useAuth } from "@/components/providers";
import { Shell } from "@/components/shell/shell";
import { LoadingPage } from "@/components/ui/empty";
import { useSpeech } from "@/lib/language";
import { homeFor, normalizePath } from "@/lib/navigation";
import { useOfflinePage } from "@/lib/offline";

const VIEWER_PATHS = ["/apps", "/security"];

/** Sends visitors to the login and keeps viewers out of the admin pages. */
export function DashboardGuard({ children }: { children: ReactNode }) {
  const { isAuthenticated, isLoading, user, logout } = useAuth();
  const router = useRouter();
  const pathname = usePathname();
  useOfflinePage(useSpeech().language);
  const allowed = user?.role === "admin" || VIEWER_PATHS.includes(normalizePath(pathname));

  useEffect(() => {
    if (isLoading) return;
    if (!isAuthenticated) {
      router.replace(`/login?next=${encodeURIComponent(`${pathname}${window.location.search}`)}`);
    } else if (!allowed) {
      router.replace(homeFor("viewer"));
    }
  }, [allowed, isAuthenticated, isLoading, pathname, router]);

  if (isLoading || !user || !allowed) {
    return <LoadingPage />;
  }
  return (
    <Shell user={user} logout={logout}>
      {children}
    </Shell>
  );
}
