const clock = new Intl.DateTimeFormat("de-DE", { timeStyle: "medium" });
const day = new Intl.DateTimeFormat("de-DE", { dateStyle: "medium" });
const exact = new Intl.DateTimeFormat("de-DE", { dateStyle: "medium", timeStyle: "medium" });

export function formatClock(value: string) {
  return clock.format(new Date(value));
}

export function formatDay(value: string) {
  return day.format(new Date(value));
}

export function formatExact(value: string) {
  return exact.format(new Date(value));
}

export function formatDuration(ms: number) {
  if (ms < 1) return "< 1 ms";
  if (ms < 1000) return `${ms} ms`;
  return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`;
}

export type LineTone = "warn" | "bad" | undefined;

export function statusTone(status: number | undefined): LineTone {
  if (!status || status < 400) return undefined;
  return status >= 500 ? "bad" : "warn";
}
