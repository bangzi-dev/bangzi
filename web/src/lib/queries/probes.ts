import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";

// Detection locations (probes) live on their own page now; the monitor form,
// monitor detail and the status-page editor still read the same list, so the
// query key stays ["probes"] — a detail entry hangs below it and one
// invalidation refreshes both.
const probesKeys = {
  probes: () => ["probes"] as const,
  probe: (id: string) => ["probes", id] as const,
};

export const probesQueryOptions = () =>
  queryOptions({
    queryKey: probesKeys.probes(),
    queryFn: () => api.probes(),
  });

export const probeDetailQueryOptions = (id: string) =>
  queryOptions({
    queryKey: probesKeys.probe(id),
    queryFn: () => api.probeDetail(id),
  });

export function useProbesQuery() {
  return useQuery(probesQueryOptions());
}

export function useProbeDetailQuery(id: string | null) {
  return useQuery({
    ...probeDetailQueryOptions(id ?? ""),
    enabled: id !== null,
  });
}

export function invalidateProbeQueries(client: QueryClientLike) {
  return client.invalidateQueries({ queryKey: probesKeys.probes() });
}
