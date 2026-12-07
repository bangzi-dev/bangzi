export const EMPTY = "—";

export function formatDateTime(iso: string | undefined, locale?: string): string {
  if (!iso) return EMPTY;
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return EMPTY;
  return new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: "medium",
  }).format(date);
}

export function formatTime(iso: string | undefined, locale?: string): string {
  if (!iso) return EMPTY;
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return EMPTY;
  return new Intl.DateTimeFormat(locale, { timeStyle: "medium" }).format(date);
}

const RELATIVE_UNITS: ReadonlyArray<[Intl.RelativeTimeFormatUnit, number]> = [
  ["year", 31536000],
  ["month", 2592000],
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
  ["second", 1],
];

export function formatRelativeTime(iso: string | undefined, now: number = Date.now(), locale?: string): string {
  if (!iso) return EMPTY;
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return EMPTY;
  const deltaSec = (date.getTime() - now) / 1000;
  const formatter = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
  for (const [unit, seconds] of RELATIVE_UNITS) {
    if (Math.abs(deltaSec) >= seconds || unit === "second") {
      return formatter.format(Math.round(deltaSec / seconds), unit);
    }
  }
  return formatter.format(0, "second");
}

export function formatLatency(ms: number | undefined): string {
  if (ms === undefined || Number.isNaN(ms)) return EMPTY;
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)} s`;
  if (ms < 1) return "<1 ms";
  return `${Math.round(ms)} ms`;
}

export function formatPercent(ratio: number | undefined, digits = 2, locale?: string): string {
  if (ratio === undefined || Number.isNaN(ratio)) return EMPTY;
  return new Intl.NumberFormat(locale, {
    style: "percent",
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(ratio);
}

export function formatDuration(totalSeconds: number, locale?: string): string {
  if (!Number.isFinite(totalSeconds) || totalSeconds < 0) return EMPTY;
  const parts: string[] = [];
  const units: ReadonlyArray<[Intl.NumberFormatOptions["unit"], number]> = [
    ["day", 86400],
    ["hour", 3600],
    ["minute", 60],
    ["second", 1],
  ];
  let remaining = Math.floor(totalSeconds);
  for (const [unit, size] of units) {
    const value = Math.floor(remaining / size);
    if (value === 0) continue;
    remaining -= value * size;
    parts.push(new Intl.NumberFormat(locale, { style: "unit", unit, unitDisplay: "short" }).format(value));
    if (parts.length === 2) break;
  }
  const zero = new Intl.NumberFormat(locale, { style: "unit", unit: "second", unitDisplay: "short" }).format(0);
  return parts.length > 0 ? parts.join(" ") : zero;
}
