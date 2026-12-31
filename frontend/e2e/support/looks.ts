import { expect, type Page, type Request } from "@playwright/test";

/** Everything the browser complains about. */
export function complaints(page: Page) {
  const found: string[] = [];
  page.on("pageerror", (error) => found.push(`${page.url()}: ${error.message}`));
  page.on("console", (message) => {
    // Chromium remarks on files that a page loads early and uses late.
    const slow = message.text().includes("was preloaded using link preload");
    if (!slow && (message.type() === "error" || message.type() === "warning")) found.push(`${page.url()}: ${message.text()} ${message.location().url}`);
  });
  return found;
}

/** Waits until a page has everything it asked for. The live view of the log always has a request open. */
export function loading(page: Page) {
  const open = new Set<Request>();
  let last = 0;
  page.on("request", (request) => {
    if (!request.url().includes("wait=")) open.add(request);
  });
  const done = (request: Request) => {
    open.delete(request);
    last = Date.now();
  };
  page.on("requestfinished", done).on("requestfailed", done);
  return () => expect.poll(() => open.size === 0 && Date.now() - last > 120, { intervals: [40] }).toBe(true);
}

/** What sticks out of the window at the side. */
export async function tooWide(page: Page) {
  return page.evaluate(() => {
    const room = document.documentElement.clientWidth;
    if (document.documentElement.scrollWidth <= room && (document.querySelector("main")?.scrollWidth ?? 0) <= room) return [];
    const wide = [...document.querySelectorAll("main *")].filter((item) => item.getBoundingClientRect().right > room + 1);
    return (wide.length > 0 ? wide : [document.body]).slice(-3).map((item) => `${item.tagName} ${item.textContent?.slice(0, 40)}`);
  });
}
