import type { BuildInfo } from "./types";

export const EMPTY = "—";

/**
 * Labels the build a deployment is running: "v0.0.1" for a release, "dev" for
 * a source build.
 *
 * The server decides which spelling applies and sends both (`tag` and
 * `version`); this only picks. Guessing a `v` here is what produced three
 * spellings for one release across the CLI, the API and the console.
 */
export function formatBuildVersion(info: BuildInfo | null | undefined): string {
  return info?.tag || info?.version || "";
}

/**
 * The detail behind the version: it is where the commit hash belongs, since the
 * footer has room for one short string and a bug report needs the hash.
 *
 * The date stays RFC3339 rather than going through formatDateTime: this string
 * exists to be copied into a bug report, where "2026-12-10T00:00:00Z" is
 * unambiguous and a localized time is not.
 */
export function formatBuildDetail(info: BuildInfo | null | undefined): string {
  if (!info?.version) return "";
  return [formatBuildVersion(info), info.commit, info.date].filter(Boolean).join(" · ");
}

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

// How long something has been up reads as a countdown of units rather than a
// localized duration, so the abbreviations are fixed instead of Intl's.
const UPTIME_UNITS: ReadonlyArray<[string, number]> = [
  ["y", 31536000],
  ["mo", 2592000],
  ["d", 86400],
  ["h", 3600],
  ["m", 60],
  ["s", 1],
];

/** Formats a streak as up to four units, for example "5mo 23d 11h 40m". */
export function formatUptimeDuration(totalSeconds: number): string {
  if (!Number.isFinite(totalSeconds) || totalSeconds < 0) return EMPTY;
  let remaining = Math.floor(totalSeconds);
  const parts: string[] = [];
  for (const [suffix, size] of UPTIME_UNITS) {
    const value = Math.floor(remaining / size);
    if (value === 0) continue;
    remaining -= value * size;
    parts.push(`${value}${suffix}`);
    if (parts.length === 4) break;
  }
  return parts.length > 0 ? parts.join(" ") : "0s";
}

/** Formats a check interval the way the monitor rows show it, for example "30m". */
export function formatInterval(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return EMPTY;
  const parts: string[] = [];
  let remaining = Math.floor(seconds);
  for (const [suffix, size] of UPTIME_UNITS) {
    const value = Math.floor(remaining / size);
    if (value === 0) continue;
    remaining -= value * size;
    parts.push(`${value}${suffix}`);
    if (parts.length === 2) break;
  }
  return parts.length > 0 ? parts.join(" ") : "0s";
}
