"use client";

import { useAuthConfig } from "@/components/auth/use-auth-config";
import { JoinView } from "@/components/join/join-view";
import { useJoin } from "@/components/join/use-join";
import { LoadingPage } from "@/components/ui/empty";

export default function JoinPage() {
  const config = useAuthConfig();
  const join = useJoin();
  if (!config || (!join.view && !join.error)) {
    return <LoadingPage />;
  }
  return <JoinView ui={config.ui} {...join} />;
}
