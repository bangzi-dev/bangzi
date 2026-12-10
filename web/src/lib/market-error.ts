import { ApiError } from "./api";
import type { TranslationKey } from "./i18n";
import type { MarketAttempt } from "./types";

// The buckets the market UI has copy for. They differ by what the operator can
// do next, not by HTTP semantics: fix the URL, fix the server's network, wait,
// or file a report.
export type MarketGroup =
  | "not_configured"
  | "not_found"
  | "access_denied"
  | "invalid_index"
  | "unreachable"
  | "remote_error"
  | "unknown";

export type MarketFailure = {
  group: MarketGroup;
  attempts: MarketAttempt[];
  hosts: string[];
  status?: number;
};

const REASON_GROUP: Record<string, MarketGroup> = {
  not_configured: "not_configured",
  not_found: "not_found",
  unauthorized: "access_denied",
  forbidden: "access_denied",
  parse: "invalid_index",
  // The bytes parsed; this host is simply too old for the schema they use.
  unsupported: "invalid_index",
  timeout: "unreachable",
  dns: "unreachable",
  refused: "unreachable",
  canceled: "unreachable",
  read: "unreachable",
  request: "unreachable",
  server_error: "remote_error",
  rate_limited: "remote_error",
  status: "remote_error",
};

// The classification lives in the error envelope, so an older host that only
// sends `{"error": "..."}` gets the text sniff below rather than a blank card.
function groupFromMessage(message: string): MarketGroup {
  if (/no plugin index URL is configured/i.test(message)) return "not_configured";
  if (/status 404|not found/i.test(message)) return "not_found";
  if (/status 40[13]/i.test(message)) return "access_denied";
  if (/parse index|index version/i.test(message)) return "invalid_index";
  if (/status 5\d\d|status 429/i.test(message)) return "remote_error";
  if (/dial tcp|no such host|connection refused|i\/o timeout|deadline exceeded|context canceled/i.test(message)) {
    return "unreachable";
  }
  return "unknown";
}

export function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

export function classifyMarketError(error: unknown): MarketFailure {
  const attempts = error instanceof ApiError ? (error.attempts ?? []) : [];
  const message = error instanceof Error ? error.message : String(error ?? "");
  const code = error instanceof ApiError ? error.code : undefined;

  const group =
    (code && REASON_GROUP[code]) ||
    (attempts.length > 0 ? REASON_GROUP[attempts[0].reason] : undefined) ||
    groupFromMessage(message);

  const hosts = [...new Set(attempts.map((attempt) => hostOf(attempt.url)).filter(Boolean))];
  const status = attempts.find((attempt) => attempt.status)?.status;

  return { group, attempts, hosts, status };
}

// One sentence per bucket, shared by the market card and the install toast so
// the two never describe the same failure differently.
export const MARKET_ERROR_COPY: Record<MarketGroup, TranslationKey> = {
  not_configured: "plugins.marketError.notConfigured",
  not_found: "plugins.marketError.notFound",
  access_denied: "plugins.marketError.accessDenied",
  invalid_index: "plugins.marketError.invalidIndex",
  unreachable: "plugins.marketError.unreachable",
  remote_error: "plugins.marketError.remoteError",
  unknown: "plugins.marketError.unknown",
};

export function describeMarketFailure(
  t: (key: TranslationKey, params?: Record<string, string | number>) => string,
  failure: MarketFailure,
): string {
  const text = t(MARKET_ERROR_COPY[failure.group], {
    hosts: failure.hosts.join("、"),
    status: failure.status ?? "",
  });
  // An older host can report the reason without the status, and "()" reads as a
  // bug rather than as a missing field.
  return text.replace(/\s*\(\s*\)/g, "");
}
