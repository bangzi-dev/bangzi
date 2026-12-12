import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";
import type { AppListing } from "@/lib/types";

const appKeys = {
  list: () => ["apps"] as const,
  byId: (id: number) => ["app", id] as const,
  categories: () => ["app-categories"] as const,
};

export const appsQueryOptions = () =>
  queryOptions({
    queryKey: appKeys.list(),
    queryFn: () => api.apps(),
  });

export const appQueryOptions = (id: number) =>
  queryOptions({
    queryKey: appKeys.byId(id),
    queryFn: () => api.app(id),
  });

export const appCategoriesQueryOptions = () =>
  queryOptions({
    queryKey: appKeys.categories(),
    queryFn: () => api.appCategories(),
  });

export function useAppsQuery() {
  return useQuery(appsQueryOptions());
}

export function useAppQuery(id: number) {
  // Id 0 is the editor's create mode, where there is nothing to fetch yet.
  return useQuery({ ...appQueryOptions(id), enabled: id !== 0 });
}

export function useAppCategoriesQuery() {
  return useQuery(appCategoriesQueryOptions());
}

export function invalidateAppsQueries(client: QueryClientLike) {
  return client.invalidateQueries({ queryKey: appKeys.list() });
}

// The save response is the canonical listing, and the editor adopts it into
// its form state; write it back instead of refetching.
export function cacheApp(client: QueryClientLike, saved: AppListing) {
  client.setQueryData(appKeys.byId(saved.id), saved);
}
