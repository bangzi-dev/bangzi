import { describe, expect, test } from "bun:test";
import type { QueryClientLike } from "@/lib/query-client";
import { channelDeliveriesQueryOptions, channelsQueryOptions, invalidateChannelQueries } from "@/lib/queries/channels";
import { dashboardQueryOptions, invalidateDashboardQueries } from "@/lib/queries/dashboard";
import {
  invalidateMonitorQueries,
  monitorAvailabilityQueryOptions,
  monitorIncidentsQueryOptions,
  monitorQueryOptions,
  monitorResultsQueryOptions,
  monitorsQueryOptions,
} from "@/lib/queries/monitors";
import {
  invalidatePluginQueries,
  marketQueryOptions,
  pluginQueryOptions,
  pluginsQueryOptions,
} from "@/lib/queries/plugins";
import {
  cacheSettings,
  invalidateMaintenanceQueries,
  invalidateTokenQueries,
  maintenancesQueryOptions,
  settingsQueryOptions,
  tokensQueryOptions,
} from "@/lib/queries/settings";
import {
  invalidateProbeQueries,
  probeDetailQueryOptions,
  probeTrendQueryOptions,
  probesQueryOptions,
} from "@/lib/queries/probes";
import {
  announcementsQueryOptions,
  cacheStatusPage,
  invalidateAnnouncementQueries,
  invalidateStatusPagesQueries,
  statusPageQueryOptions,
  statusPagesQueryOptions,
} from "@/lib/queries/status-pages";
import type { Settings, StatusPage } from "@/lib/types";

const keyOf = (options: { queryKey: readonly unknown[] }) => [...options.queryKey];

type Recorded =
  { op: "invalidate"; queryKey: readonly unknown[] } | { op: "set"; queryKey: readonly unknown[]; value: unknown };

function fakeClient(): { client: QueryClientLike; calls: Recorded[] } {
  const calls: Recorded[] = [];
  const client = {
    invalidateQueries: async ({ queryKey }: { queryKey: readonly unknown[] }) => {
      calls.push({ op: "invalidate", queryKey });
    },
    setQueryData: (queryKey: readonly unknown[], value: unknown) => {
      calls.push({ op: "set", queryKey, value });
      return value;
    },
  } as unknown as QueryClientLike;
  return { client, calls };
}

describe("query options", () => {
  test("keys are stable, structured and carry every input", () => {
    expect(keyOf(dashboardQueryOptions())).toEqual(["dashboard"]);
    expect(keyOf(monitorsQueryOptions())).toEqual(["monitors"]);
    expect(keyOf(monitorQueryOptions(7))).toEqual(["monitor", 7]);
    expect(keyOf(monitorIncidentsQueryOptions(7))).toEqual(["monitor-incidents", 7]);
    expect(keyOf(pluginsQueryOptions())).toEqual(["plugins"]);
    expect(keyOf(pluginQueryOptions("bark"))).toEqual(["plugin", "bark"]);
    expect(keyOf(marketQueryOptions())).toEqual(["market"]);
    expect(keyOf(statusPageQueryOptions(3))).toEqual(["status-page", 3]);
    expect(keyOf(announcementsQueryOptions(3))).toEqual(["announcements", 3]);
    expect(keyOf(tokensQueryOptions())).toEqual(["tokens"]);
    expect(keyOf(channelsQueryOptions())).toEqual(["channels"]);
    expect(keyOf(channelDeliveriesQueryOptions(9))).toEqual(["channel-deliveries", 9]);
    expect(keyOf(settingsQueryOptions())).toEqual(["settings"]);
    expect(keyOf(probesQueryOptions())).toEqual(["probes", "24h"]);
    expect(keyOf(probesQueryOptions("30d"))).toEqual(["probes", "30d"]);
    // The detail hangs below the list key, so invalidateProbeQueries (a
    // prefix invalidation) refreshes an open detail along with the list.
    expect(keyOf(probeDetailQueryOptions("probe-1"))).toEqual(["probes", "probe-1", "24h"]);
    expect(keyOf(probeTrendQueryOptions("probe-1", "7d"))).toEqual(["probes", "probe-1", "trend", "7d"]);
    expect(keyOf(maintenancesQueryOptions())).toEqual(["maintenances"]);
    expect(keyOf(statusPagesQueryOptions())).toEqual(["status-pages"]);
  });

  test("windowed queries normalize the all-locations probe and expire fast", () => {
    expect(keyOf(monitorResultsQueryOptions(7, undefined, "24h"))).toEqual(["monitor-results", 7, "all", "24h"]);
    expect(keyOf(monitorResultsQueryOptions(7, "p1", "7d"))).toEqual(["monitor-results", 7, "p1", "7d"]);
    expect(monitorResultsQueryOptions(7, undefined, "24h").gcTime).toBe(60_000);
    expect(keyOf(monitorAvailabilityQueryOptions(7, undefined, {}))).toEqual([
      "monitor-availability",
      7,
      "all",
      "",
      "",
    ]);
    expect(keyOf(monitorAvailabilityQueryOptions(7, "p1", { from: "a", to: "b" }))).toEqual([
      "monitor-availability",
      7,
      "p1",
      "a",
      "b",
    ]);
  });

  test("polling is an option and the market payload is cached across visits", () => {
    expect(monitorsQueryOptions(20_000).refetchInterval).toBe(20_000);
    expect(dashboardQueryOptions(15_000).refetchInterval).toBe(15_000);
    expect(marketQueryOptions().staleTime).toBe(5 * 60_000);
  });
});

describe("invalidation helpers", () => {
  test("a monitor change invalidates list, aggregates and the detail views", async () => {
    const { client, calls } = fakeClient();
    await invalidateMonitorQueries(client, 7);
    expect(calls).toEqual([
      { op: "invalidate", queryKey: ["monitors"] },
      { op: "invalidate", queryKey: ["dashboard"] },
      { op: "invalidate", queryKey: ["monitor", 7] },
      { op: "invalidate", queryKey: ["monitor-results", 7] },
      { op: "invalidate", queryKey: ["monitor-incidents", 7] },
      { op: "invalidate", queryKey: ["monitor-availability", 7] },
    ]);
  });

  test("without an id only list-level keys are invalidated", async () => {
    const { client, calls } = fakeClient();
    await invalidateMonitorQueries(client);
    expect(calls).toEqual([
      { op: "invalidate", queryKey: ["monitors"] },
      { op: "invalidate", queryKey: ["dashboard"] },
    ]);
  });

  test("canonical responses are written back, not refetched", () => {
    const { client, calls } = fakeClient();
    const settings = { timezone: "UTC" } as Settings;
    cacheSettings(client, settings);
    const page = { id: 3 } as StatusPage;
    cacheStatusPage(client, page);
    expect(calls).toEqual([
      { op: "set", queryKey: ["settings"], value: settings },
      { op: "set", queryKey: ["status-page", 3], value: page },
    ]);
  });

  test("single-key helpers invalidate exactly their domain list", async () => {
    const { client, calls } = fakeClient();
    await invalidateDashboardQueries(client);
    await invalidateChannelQueries(client);
    await invalidateStatusPagesQueries(client);
    await invalidateAnnouncementQueries(client, 3);
    await invalidateProbeQueries(client);
    await invalidateTokenQueries(client);
    await invalidateMaintenanceQueries(client);
    expect(calls).toEqual([
      { op: "invalidate", queryKey: ["dashboard"] },
      { op: "invalidate", queryKey: ["channels"] },
      { op: "invalidate", queryKey: ["status-pages"] },
      { op: "invalidate", queryKey: ["announcements", 3] },
      { op: "invalidate", queryKey: ["probes"] },
      { op: "invalidate", queryKey: ["tokens"] },
      { op: "invalidate", queryKey: ["maintenances"] },
    ]);
  });

  test("plugin changes invalidate list, market and the touched plugin", async () => {
    const withId = fakeClient();
    await invalidatePluginQueries(withId.client, "bark");
    expect(withId.calls).toEqual([
      { op: "invalidate", queryKey: ["plugins"] },
      { op: "invalidate", queryKey: ["market"] },
      { op: "invalidate", queryKey: ["plugin", "bark"] },
    ]);
    const withoutId = fakeClient();
    await invalidatePluginQueries(withoutId.client);
    expect(withoutId.calls).toEqual([
      { op: "invalidate", queryKey: ["plugins"] },
      { op: "invalidate", queryKey: ["market"] },
    ]);
  });
});

describe("monitor results queryFn", () => {
  // The window used to be computed in the page from a ticking clock; it
  // now lives in the options factory. Stub fetch to capture the request
  // the factory builds, without a server.
  test("computes a sliding window ending now for the selected range", async () => {
    const originalFetch = globalThis.fetch;
    const urls: string[] = [];
    globalThis.fetch = (async (input: string | URL | Request) => {
      urls.push(String(input));
      return new Response("[]", { status: 200, headers: { "content-type": "application/json" } });
    }) as typeof fetch;
    try {
      const runQuery = monitorResultsQueryOptions(7, undefined, "1h").queryFn as unknown as (
        ctx: unknown,
      ) => Promise<unknown>;
      await runQuery({});
      await (monitorResultsQueryOptions(7, "p1", "24h").queryFn as unknown as (ctx: unknown) => Promise<unknown>)({});
    } finally {
      globalThis.fetch = originalFetch;
    }
    expect(urls).toHaveLength(2);
    const first = new URL(urls[0], "http://test");
    expect(first.pathname).toBe("/api/v1/monitors/7/results");
    expect(first.searchParams.get("limit")).toBe("500");
    expect(first.searchParams.has("probeId")).toBe(false);
    const spanSeconds =
      (Date.parse(first.searchParams.get("to")!) - Date.parse(first.searchParams.get("from")!)) / 1000;
    expect(Math.abs(spanSeconds - 3600)).toBeLessThan(2);
    const second = new URL(urls[1], "http://test");
    expect(second.searchParams.get("probeId")).toBe("p1");
    const spanDay = (Date.parse(second.searchParams.get("to")!) - Date.parse(second.searchParams.get("from")!)) / 1000;
    expect(Math.abs(spanDay - 86400)).toBeLessThan(2);
  });
});
