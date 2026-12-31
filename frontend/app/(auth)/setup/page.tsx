"use client";

import { useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { FirstStart } from "@/components/first-start/first-start";
import { LoadingPage } from "@/components/ui/empty";

function SetupContent() {
  return <FirstStart initialCode={useSearchParams().get("code") ?? ""} />;
}

export default function SetupPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <SetupContent />
    </Suspense>
  );
}
