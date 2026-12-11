export { cn } from "cn";

/** Toggle a value in a list, returning a new list (checkbox-group state). */
export function toggleValue<T>(list: readonly T[], value: T): T[] {
  return list.includes(value) ? list.filter((item) => item !== value) : [...list, value];
}

export function parseTags(input: string): string[] {
  return input
    .split(",")
    .map((tag) => tag.trim())
    .filter((tag) => tag.length > 0);
}

// Native fetch failures (offline, connection refused, server unreachable)
// surface as a browser-generated TypeError whose message is English in every
// UI language ("Failed to fetch", "Load failed", "NetworkError when
// attempting to fetch resource"). errorMessage maps those to NETWORK_ERROR,
// a sentinel the UI layer replaces with the translated state.networkError
// string; the raw browser wording must never reach the screen.
export const NETWORK_ERROR = "__network_error__";

const NETWORK_ERROR_MESSAGES = new Set([
  "Failed to fetch",
  "Load failed",
  "NetworkError when attempting to fetch resource.",
]);

export function isNetworkError(error: unknown): boolean {
  if (!(error instanceof Error)) return false;
  if (NETWORK_ERROR_MESSAGES.has(error.message)) return true;
  // fetch() rejects with TypeError for network-level failures in every
  // browser; ApiError (HTTP responses) is a plain Error. The keyword
  // check keeps unrelated TypeErrors (e.g. a programming bug's "undefined
  // is not an object") from being misreported as network failures.
  return error instanceof TypeError && /fetch|network|load failed/i.test(error.message);
}

export function errorMessage(error: unknown, networkErrorText?: () => string): string {
  if (isNetworkError(error)) return networkErrorText ? networkErrorText() : NETWORK_ERROR;
  if (error instanceof Error) return error.message;
  if (typeof error === "string") return error;
  return String(error);
}
