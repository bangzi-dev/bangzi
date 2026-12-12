import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";
import type { Settings } from "@/lib/types";

// Settings-domain resources: the settings document itself, API tokens and
// maintenance windows (listed on their own page, edited alongside). Probes
// moved to lib/queries/probes with their own page.
const settingsKeys = {
  settings: () => ["settings"] as const,
  tokens: () => ["tokens"] as const,
  maintenances: () => ["maintenances"] as const,
};

export const settingsQueryOptions = () =>
  queryOptions({
    queryKey: settingsKeys.settings(),
    queryFn: () => api.settings(),
  });

export const tokensQueryOptions = () =>
  queryOptions({
    queryKey: settingsKeys.tokens(),
    queryFn: () => api.tokens(),
  });

export const maintenancesQueryOptions = () =>
  queryOptions({
    queryKey: settingsKeys.maintenances(),
    queryFn: () => api.maintenances(),
  });

export function useSettingsQuery() {
  return useQuery(settingsQueryOptions());
}

export function useTokensQuery() {
  return useQuery(tokensQueryOptions());
}

export function useMaintenancesQuery() {
  return useQuery(maintenancesQueryOptions());
}

// The update response is the canonical settings document; the page adopts
// it into its form state and this write-back keeps cache and form in step
// without a refetch (which would reset the form via the sync effect).
export function cacheSettings(client: QueryClientLike, saved: Settings) {
  client.setQueryData(settingsKeys.settings(), saved);
}

export function invalidateTokenQueries(client: QueryClientLike) {
  return client.invalidateQueries({ queryKey: settingsKeys.tokens() });
}

export function invalidateMaintenanceQueries(client: QueryClientLike) {
  return client.invalidateQueries({ queryKey: settingsKeys.maintenances() });
}
