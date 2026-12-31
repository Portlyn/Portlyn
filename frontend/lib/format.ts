/** The dashboard speaks English, with the day before the month. */
export const LOCALE = "en-GB";

export function hasDate(value?: string | null): value is string {
  if (!value) {
    return false;
  }
  const time = new Date(value).getTime();
  return Number.isFinite(time) && time > 0;
}

export function formatDateTime(value?: string | null, empty = "Never") {
  if (!hasDate(value)) {
    return empty;
  }

  return new Intl.DateTimeFormat(LOCALE, {
    dateStyle: "medium",
    timeStyle: "short"
  }).format(new Date(value));
}

export function formatNumber(value: number, digits = 2) {
  return new Intl.NumberFormat(LOCALE, {
    maximumFractionDigits: digits
  }).format(value);
}

/** The API writes its messages in lower case and without a full stop. */
export function sentence(text: string) {
  const start = text.charAt(0).toUpperCase() + text.slice(1);
  return /[.!?]$/.test(start) ? start : `${start}.`;
}

/** For example "in 12 days" or "2 hours ago". */
export function formatRelative(value?: string | null, empty = "Never", now = Date.now()) {
  if (!hasDate(value)) {
    return empty;
  }
  const difference = new Date(value).getTime() - now;
  const count = (size: number) => Math.round(difference / size);
  const text = new Intl.RelativeTimeFormat("en");
  const minutes = count(60_000);
  const hours = count(3_600_000);
  const days = count(86_400_000);
  if (minutes === 0) return "just now";
  if (Math.abs(minutes) < 60) return text.format(minutes, "minute");
  if (Math.abs(hours) < 48) return text.format(hours, "hour");
  if (Math.abs(days) < 100) return text.format(days, "day");
  if (Math.abs(days) < 700) return text.format(Math.round(days / 30.44), "month");
  return text.format(Math.round(days / 365.25), "year");
}
