// Pure, framework-free validators shared by every hand-written form.
//
// These exist because the console used to do `Number("")` in onChange handlers,
// which silently turned a cleared numeric field into 0 and submitted it. The
// contract here is strict on purpose: an empty or out-of-bounds string is
// invalid (null), never a coerced number.

/** Parse a whole number input. Returns null for empty, fractional, or out-of-bounds text. */
export function parseBoundedInteger(value: string, min: number, max?: number): number | null {
  const trimmed = value.trim();
  if (trimmed === "") return null;
  const parsed = Number(trimmed);
  if (!Number.isInteger(parsed) || parsed < min) return null;
  if (max !== undefined && parsed > max) return null;
  return parsed;
}

/** True for absolute http(s) URLs — the same rule the settings endpoint enforces. */
export function isHttpUrl(value: string): boolean {
  try {
    const url = new URL(value.trim());
    return url.protocol === "http:" || url.protocol === "https:";
  } catch {
    return false;
  }
}

/** Status page slugs: lowercase letters, digits, single dashes between segments. */
export function isSlug(value: string): boolean {
  return /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(value.trim());
}

export type HeaderRowError = "incomplete" | "duplicate";

export interface HeaderValidation {
  /** Row index -> problem. Empty when every row is usable or deliberately blank. */
  errors: Record<number, HeaderRowError>;
  isValid: boolean;
}

/**
 * Validate editable header rows before they become a Record.
 * A completely blank row is ignored (the user is mid-edit). A row with only a
 * key or only a value is reported incomplete instead of being dropped, and a
 * repeated key (HTTP header names are case-insensitive) is reported on every
 * offending row instead of silently overwriting the earlier value.
 */
export function validateHeaderRows(rows: ReadonlyArray<{ key: string; value: string }>): HeaderValidation {
  const errors: Record<number, HeaderRowError> = {};
  const seen = new Map<string, number>();
  rows.forEach((row, index) => {
    const key = row.key.trim();
    const value = row.value.trim();
    if (key === "" && value === "") return;
    if (key === "" || value === "") {
      errors[index] = "incomplete";
      return;
    }
    const folded = key.toLowerCase();
    const first = seen.get(folded);
    if (first !== undefined) {
      errors[first] = "duplicate";
      errors[index] = "duplicate";
    } else {
      seen.set(folded, index);
    }
  });
  return { errors, isValid: Object.keys(errors).length === 0 };
}
