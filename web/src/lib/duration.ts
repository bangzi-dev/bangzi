// Pure duration arithmetic shared by DurationField and the monitor form.
//
// The API stores every duration as whole seconds. These helpers convert
// between that canonical total and the amount+unit pair a person actually
// thinks in ("5 hours", not 18000 seconds), so the conversion rule lives in
// exactly one place instead of being re-derived per field.

export type DurationUnitKey = "second" | "minute" | "hour" | "day";

export const DURATION_UNIT_SECONDS: Record<DurationUnitKey, number> = {
  second: 1,
  minute: 60,
  hour: 3600,
  day: 86400,
};

export const DURATION_UNIT_KEYS: ReadonlyArray<DurationUnitKey> = ["second", "minute", "hour", "day"];

/** Whole seconds for an amount in a unit, or null when it is not a whole number of seconds. */
export function composeDuration(amount: number, unit: DurationUnitKey): number | null {
  if (!Number.isFinite(amount) || amount < 0) return null;
  const total = amount * DURATION_UNIT_SECONDS[unit];
  return Number.isInteger(total) ? total : null;
}

/**
 * Splits a total into the amount+unit pair to display: the largest allowed
 * unit that divides the total exactly (18000s shows as 5 hours, not
 * 300 minutes), falling back to the smallest allowed unit. Zero shows in
 * the smallest allowed unit so a "0" stays a plain 0 rather than 0 days.
 * `allowed` must be in ascending order; its first entry is the fallback.
 */
export function decomposeDuration(
  totalSeconds: number,
  allowed: ReadonlyArray<DurationUnitKey>,
): { amount: number; unit: DurationUnitKey } {
  const smallest = allowed[0] ?? "second";
  if (!Number.isFinite(totalSeconds) || totalSeconds <= 0) return { amount: 0, unit: smallest };
  for (let index = allowed.length - 1; index >= 0; index--) {
    const unit = allowed[index] ?? smallest;
    const size = DURATION_UNIT_SECONDS[unit];
    if (totalSeconds % size === 0) return { amount: totalSeconds / size, unit };
  }
  return { amount: totalSeconds / DURATION_UNIT_SECONDS[smallest], unit: smallest };
}

/** Formats an amount without a trailing ".0" (1.5 stays 1.5, 2 stays 2). */
export function formatDurationAmount(amount: number): string {
  if (!Number.isFinite(amount)) return "";
  return Number.isInteger(amount) ? String(amount) : String(Math.round(amount * 1000) / 1000);
}

/** Parses a canonical seconds string ("", junk and negatives are null, never coerced). */
export function parseTotalSeconds(value: string): number | null {
  const trimmed = value.trim();
  if (trimmed === "") return null;
  const parsed = Number(trimmed);
  if (!Number.isInteger(parsed) || parsed < 0) return null;
  return parsed;
}

const DURATION_STRING_UNIT_SECONDS: Record<string, number> = { s: 1, m: 60, h: 3600, d: 86400 };

/**
 * Parses a compact duration string ("5h", "1h30m", "90s", "2d") into whole
 * seconds, the syntax config-file tools use. Segments may repeat and carry
 * fractions ("1.5h"); the total must land on a whole second. A bare integer
 * is read as seconds. Anything else is null, never partially parsed.
 */
export function parseDurationString(value: string): number | null {
  const compact = value.trim().toLowerCase().replace(/\s+/g, "");
  if (compact === "") return null;
  if (/^\d+$/.test(compact)) return Number(compact);
  if (!/^(?:\d+(?:\.\d+)?[smhd])+$/.test(compact)) return null;
  let total = 0;
  for (const match of compact.matchAll(/(\d+(?:\.\d+)?)([smhd])/g)) {
    const amount = Number(match[1]);
    const unit = DURATION_STRING_UNIT_SECONDS[match[2] ?? ""];
    if (!Number.isFinite(amount) || unit === undefined) return null;
    total += amount * unit;
  }
  return Number.isInteger(total) ? total : null;
}
