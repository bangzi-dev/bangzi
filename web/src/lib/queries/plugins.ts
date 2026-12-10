import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";

const pluginKeys = {
  list: () => ["plugins"] as const,
  byId: (id: string) => ["plugin", id] as const,
  market: () => ["market"] as const,
};

export const pluginsQueryOptions = () =>
  queryOptions({
    queryKey: pluginKeys.list(),
    queryFn: () => api.plugins(),
  });

export const pluginQueryOptions = (id: string) =>
  queryOptions({
    queryKey: pluginKeys.byId(id),
    queryFn: () => api.plugin(id),
  });

// The registry round-trip takes seconds while the installed list answers
// immediately, so the market payload is cached across visits and only the
// explicit refresh button (invalidatePluginQueries) forces a re-pull.
export const marketQueryOptions = () =>
  queryOptions({
    queryKey: pluginKeys.market(),
    queryFn: () => api.market(),
    staleTime: 5 * 60_000,
  });

export function usePluginsQuery() {
  return useQuery(pluginsQueryOptions());
}

// Null id means no plugin is selected (drawer closed, non-plugin form
// kind); the query stays disabled and `data` is undefined, matching what
// callers derived from the old resolve-undefined load.
export function usePluginQuery(id: string | null) {
  return useQuery({
    ...pluginQueryOptions(id ?? ""),
    enabled: id !== null,
  });
}

export function useMarketQuery() {
  return useQuery(marketQueryOptions());
}

export async function invalidatePluginQueries(client: QueryClientLike, id?: string): Promise<void> {
  const invalidations: Promise<void>[] = [
    client.invalidateQueries({ queryKey: pluginKeys.list() }),
    client.invalidateQueries({ queryKey: pluginKeys.market() }),
  ];
  if (id) invalidations.push(client.invalidateQueries({ queryKey: pluginKeys.byId(id) }));
  await Promise.all(invalidations);
}
