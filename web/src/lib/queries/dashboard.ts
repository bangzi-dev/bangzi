import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";

// Keys are exported (read-only) only for sibling domain modules in this
// folder that must invalidate this query (a monitor change moves the
// aggregates). Pages never see key shapes.
export const dashboardKeys = {
  root: () => ["dashboard"] as const,
};

export const dashboardQueryOptions = (pollMs?: number) =>
  queryOptions({
    queryKey: dashboardKeys.root(),
    queryFn: () => api.dashboard(),
    refetchInterval: pollMs,
  });

export function useDashboardQuery(pollMs?: number) {
  return useQuery(dashboardQueryOptions(pollMs));
}

export function invalidateDashboardQueries(client: QueryClientLike) {
  return client.invalidateQueries({ queryKey: dashboardKeys.root() });
}
