import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QueryClientLike } from "@/lib/query-client";

const channelKeys = {
  list: () => ["channels"] as const,
  deliveries: (channelId: number) => ["channel-deliveries", channelId] as const,
};

export const channelsQueryOptions = () =>
  queryOptions({
    queryKey: channelKeys.list(),
    queryFn: () => api.channels(),
  });

export const channelDeliveriesQueryOptions = (channelId: number) =>
  queryOptions({
    queryKey: channelKeys.deliveries(channelId),
    queryFn: () => api.channelDeliveries(channelId),
  });

export function useChannelsQuery() {
  return useQuery(channelsQueryOptions());
}

// Null channel means the history panel is closed; the query stays disabled
// (the placeholder id never becomes observed, so it is collected by gc).
export function useChannelDeliveriesQuery(channelId: number | null) {
  return useQuery({
    ...channelDeliveriesQueryOptions(channelId ?? 0),
    enabled: channelId !== null,
  });
}

export function invalidateChannelQueries(client: QueryClientLike) {
  return client.invalidateQueries({ queryKey: channelKeys.list() });
}
