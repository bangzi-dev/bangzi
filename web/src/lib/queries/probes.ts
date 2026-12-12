import { keepPreviousData, queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";
import type { ProbeWindow } from "@/lib/types";

// Detection locations (probes) live on their own page now; the monitor form,
// monitor detail and the status-page editor still read the same list. Keys
// hang below the ["probes"] prefix — list per window, detail and trend per
// probe — so one invalidation refreshes all of them.
const probesKeys = {
  probes: (window: ProbeWindow) => ["probes", window] as const,
  probe: (id: string, window: ProbeWindow) => ["probes", id, window] as const,
  trend: (id: string, window: ProbeWindow) => ["probes", id, "trend", window] as const,
  root: () => ["probes"] as const,
};

export const probesQueryOptions = (window: ProbeWindow = "24h") =>
  queryOptions({
    queryKey: probesKeys.probes(window),
    queryFn: () => api.probes(window),
    // Switching windows shows the previous window's numbers until the new
    // ones land instead of flashing the list empty.
    placeholderData: keepPreviousData,
  });

export const probeDetailQueryOptions = (id: string, window: ProbeWindow = "24h") =>
  queryOptions({
    queryKey: probesKeys.probe(id, window),
    queryFn: () => api.probeDetail(id, window),
  });

export const probeTrendQueryOptions = (id: string, window: ProbeWindow = "24h") =>
  queryOptions({
    queryKey: probesKeys.trend(id, window),
    queryFn: () => api.probeTrend(id, window),
  });

export function useProbesQuery(window: ProbeWindow = "24h", pollMs?: number) {
  return useQuery({ ...probesQueryOptions(window), refetchInterval: pollMs });
}

export function useProbeDetailQuery(id: string | null, window: ProbeWindow = "24h") {
  return useQuery({
    ...probeDetailQueryOptions(id ?? "", window),
    enabled: id !== null,
  });
}

export function useProbeTrendQuery(id: string | null, window: ProbeWindow = "24h") {
  return useQuery({
    ...probeTrendQueryOptions(id ?? "", window),
    enabled: id !== null,
  });
}

export function invalidateProbeQueries(client: QueryClientLike) {
  return client.invalidateQueries({ queryKey: probesKeys.root() });
}
