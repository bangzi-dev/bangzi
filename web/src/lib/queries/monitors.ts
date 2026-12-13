import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";
import type { TimeRange } from "@/lib/types";
import { invalidateDashboardQueries } from "./dashboard";

// Canonical window sizes for the time-range tabs. The detail page owns the
// labels; the seconds live here because the results query computes its
// window from them.
/** Shared polling cadence for monitor lists and detail views. */
export const MONITOR_POLL_MS = 20_000;

export const MONITOR_RANGE_SECONDS: Record<TimeRange, number> = {
  "1h": 3600,
  "24h": 86400,
  "7d": 7 * 86400,
  "30d": 30 * 86400,
};

const monitorKeys = {
  list: () => ["monitors"] as const,
  byId: (id: number) => ["monitor", id] as const,
  results: (id: number, probeId: string | undefined, range: TimeRange) =>
    ["monitor-results", id, probeId ?? "all", range] as const,
  resultsPrefix: (id: number) => ["monitor-results", id] as const,
  incidents: (id: number) => ["monitor-incidents", id] as const,
  availability: (id: number, probeId: string | undefined, from: string | undefined, to: string | undefined) =>
    ["monitor-availability", id, probeId ?? "all", from ?? "", to ?? ""] as const,
  availabilityPrefix: (id: number) => ["monitor-availability", id] as const,
};

export const monitorsQueryOptions = (pollMs?: number) =>
  queryOptions({
    queryKey: monitorKeys.list(),
    queryFn: () => api.monitors(),
    refetchInterval: pollMs,
  });

export const monitorQueryOptions = (id: number) =>
  queryOptions({
    queryKey: monitorKeys.byId(id),
    queryFn: () => api.monitor(id),
  });

// The window is computed at fetch time and the key only carries the range
// bucket, so interval refetches slide the window instead of minting a new
// cache entry every poll. Short gcTime keeps the per-range entries bounded.
export const monitorResultsQueryOptions = (id: number, probeId: string | undefined, range: TimeRange) =>
  queryOptions({
    queryKey: monitorKeys.results(id, probeId, range),
    queryFn: () => {
      const to = new Date();
      const from = new Date(to.getTime() - MONITOR_RANGE_SECONDS[range] * 1000);
      // The newest-first limit must cover the whole window at the usual
      // intervals, or a 24h chart silently shows only its last hours.
      // Longer ranges are handled properly by the bucketed series (phase 2);
      // until then this keeps the common cases whole.
      return api.results(id, {
        probeId,
        from: from.toISOString(),
        to: to.toISOString(),
        limit: range === "1h" ? 500 : 2000,
      });
    },
    gcTime: 60_000,
  });

export const monitorIncidentsQueryOptions = (id: number) =>
  queryOptions({
    queryKey: monitorKeys.incidents(id),
    queryFn: () => api.monitorIncidents(id, 50),
  });

export const monitorAvailabilityQueryOptions = (
  id: number,
  probeId: string | undefined,
  applied: { from?: string; to?: string },
) =>
  queryOptions({
    queryKey: monitorKeys.availability(id, probeId, applied.from, applied.to),
    queryFn: () => api.availability(id, { probeId, from: applied.from, to: applied.to }),
    gcTime: 60_000,
  });

export function useMonitorsQuery(pollMs?: number) {
  return useQuery(monitorsQueryOptions(pollMs));
}

export function useMonitorQuery(id: number, enabled = true) {
  return useQuery({ ...monitorQueryOptions(id), enabled: enabled && id > 0 });
}

export function useMonitorResultsQuery(id: number, probeId: string | undefined, range: TimeRange, pollMs?: number) {
  return useQuery({ ...monitorResultsQueryOptions(id, probeId, range), refetchInterval: pollMs });
}

export function useMonitorIncidentsQuery(id: number) {
  return useQuery(monitorIncidentsQueryOptions(id));
}

export function useMonitorAvailabilityQuery(
  id: number,
  probeId: string | undefined,
  applied: { from?: string; to?: string },
  pollMs?: number,
) {
  return useQuery({ ...monitorAvailabilityQueryOptions(id, probeId, applied), refetchInterval: pollMs });
}

// One entry point for every monitor mutation (create/edit/delete/toggle,
// check-now). The dashboard aggregates move with any monitor change, so
// they are always invalidated, deliberately one notch wider than the
// list. Without an id (create) only list-level keys can be targeted.
export async function invalidateMonitorQueries(client: QueryClientLike, id?: number): Promise<void> {
  const invalidations: Promise<void>[] = [
    client.invalidateQueries({ queryKey: monitorKeys.list() }),
    invalidateDashboardQueries(client),
  ];
  if (id !== undefined) {
    invalidations.push(
      client.invalidateQueries({ queryKey: monitorKeys.byId(id) }),
      client.invalidateQueries({ queryKey: monitorKeys.resultsPrefix(id) }),
      client.invalidateQueries({ queryKey: monitorKeys.incidents(id) }),
      client.invalidateQueries({ queryKey: monitorKeys.availabilityPrefix(id) }),
    );
  }
  await Promise.all(invalidations);
}
