import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";
import type { StatusPage } from "@/lib/types";

const statusPageKeys = {
  list: () => ["status-pages"] as const,
  byId: (id: number) => ["status-page", id] as const,
  announcements: (pageId: number) => ["announcements", pageId] as const,
};

export const statusPagesQueryOptions = () =>
  queryOptions({
    queryKey: statusPageKeys.list(),
    queryFn: () => api.statusPages(),
  });

export const statusPageQueryOptions = (id: number) =>
  queryOptions({
    queryKey: statusPageKeys.byId(id),
    queryFn: () => api.statusPage(id),
  });

export const announcementsQueryOptions = (pageId: number) =>
  queryOptions({
    queryKey: statusPageKeys.announcements(pageId),
    queryFn: () => api.announcements(pageId),
  });

export function useStatusPagesQuery() {
  return useQuery(statusPagesQueryOptions());
}

export function useStatusPageQuery(id: number) {
  return useQuery(statusPageQueryOptions(id));
}

export function useAnnouncementsQuery(pageId: number) {
  return useQuery(announcementsQueryOptions(pageId));
}

export function invalidateStatusPagesQueries(client: QueryClientLike) {
  return client.invalidateQueries({ queryKey: statusPageKeys.list() });
}

// The update response is the canonical page, and the editor already
// adopts it into its form state; write it back instead of refetching.
export function cacheStatusPage(client: QueryClientLike, saved: StatusPage) {
  client.setQueryData(statusPageKeys.byId(saved.id), saved);
}

export function invalidateAnnouncementQueries(client: QueryClientLike, pageId: number) {
  return client.invalidateQueries({ queryKey: statusPageKeys.announcements(pageId) });
}
