import { useEffect } from "react";

/** Keeps the page that public/sw.js shows without a connection. Browsers only allow that on HTTPS and localhost. */
export function useOfflinePage(language: string) {
  // The page comes in the language that is chosen.
  useEffect(() => {
    if (!("serviceWorker" in navigator) || !("caches" in window)) return;
    const keep = async () => {
      const page = await fetch("/offline", { cache: "no-store" });
      if (!page.ok) return;
      await (await caches.open("portlyn-offline")).put("/offline", page);
      await navigator.serviceWorker.register("/sw.js");
    };
    void keep().catch(() => undefined);
  }, [language]);
}
