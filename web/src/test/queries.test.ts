import { describe, expect, test } from "bun:test";
import type { QueryClientLike } from "@/lib/query-client";
import { dashboardQueryOptions } from "@/lib/queries/dashboard";
import {
  invalidateMonitorQueries,
  monitorAvailabilityQueryOptions,
  monitorIncidentsQueryOptions,
  monitorQueryOptions,
  monitorResultsQueryOptions,
  monitorsQueryOptions,
} from "@/lib/queries/monitors";
import { marketQueryOptions, pluginQueryOptions, pluginsQueryOptions } from "@/lib/queries/plugins";
import { cacheSettings, tokensQueryOptions } from "@/lib/queries/settings";
import { announcementsQueryOptions, cacheStatusPage, statusPageQueryOptions } from "@/lib/queries/status-pages";
import type { Settings, StatusPage } from "@/lib/types";

const keyOf = (options: { queryKey: readonly unknown[] }) => [...options.queryKey];

type Recorded =
  | { op: "invalidate"; queryKey: readonly unknown[] }
  | { op: "set"; queryKey: readonly unknown[]; value: unknown };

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
});
