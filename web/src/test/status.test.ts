import { expect, test } from "bun:test";
import { aggregateStatus, bucketStatus, isOngoing, statusRank } from "@/lib/status";
import type { MonitorState, UptimeBucket } from "@/lib/types";

function state(status: MonitorState["status"], probeId = "local"): MonitorState {
  return { monitorId: 1, probeId, status, consecutiveFailures: 0 };
}

function bucket(total: number, ok: number): UptimeBucket {
  return { start: "2024-05-06T12:00:00Z", total, ok, uptimeRatio: total === 0 ? 0 : ok / total };
}

test("aggregates per-location states into one status", () => {
  expect(aggregateStatus([])).toBe("pending");
  expect(aggregateStatus([state("pending"), state("pending", "b")])).toBe("pending");
  expect(aggregateStatus([state("up"), state("up", "b")])).toBe("up");
  expect(aggregateStatus([state("down"), state("down", "b")])).toBe("down");
  expect(aggregateStatus([state("up"), state("down", "b")])).toBe("degraded");
  expect(aggregateStatus([state("up"), state("pending", "b")])).toBe("degraded");
});

test("marks a currently up monitor as degraded when it flapped in the window", () => {
  expect(aggregateStatus([state("up")], 1)).toBe("up");
  expect(aggregateStatus([state("up")], 0.98)).toBe("degraded");
  expect(aggregateStatus([state("up")], 0.98)).not.toBe("down");
});

test("classifies a bucket by how many checks passed", () => {
  expect(bucketStatus(bucket(0, 0))).toBe("pending");
  expect(bucketStatus(bucket(10, 10))).toBe("up");
  expect(bucketStatus(bucket(10, 8))).toBe("degraded");
  expect(bucketStatus(bucket(10, 2))).toBe("down");
});

test("orders statuses from most to least urgent", () => {
  expect([statusRank("up"), statusRank("pending"), statusRank("degraded"), statusRank("down")]).toEqual([3, 2, 1, 0]);
});

test("treats an incident without a resolution as ongoing", () => {
  expect(isOngoing({})).toBe(true);
  expect(isOngoing({ resolvedAt: "2024-05-06T12:00:00Z" })).toBe(false);
});

import { compareMonitors, upForSeconds } from "@/lib/status";
import { toggleValue } from "@/lib/utils";

test("upForSeconds measures the streak from the last location to recover", () => {
  const now = Date.parse("2026-05-06T12:10:00Z");
  const up = (iso?: string): MonitorState => ({ ...state("up"), upSince: iso });
  // Every location must have an upSince, and the streak is the shortest one.
  expect(upForSeconds([up("2026-05-06T12:00:00Z"), up("2026-05-06T12:05:00Z")], "up", now)).toBe(300);
  expect(upForSeconds([up()], "up", now)).toBeUndefined();
  expect(upForSeconds([up("2026-05-06T12:00:00Z")], "down", now)).toBeUndefined();
  expect(upForSeconds([], "up", now)).toBeUndefined();
});

test("compareMonitors orders by status, uptime, latency and name", () => {
  const a = { name: "alpha", status: "up" as const, uptime24h: 0.9, avgLatency24h: 300 };
  const b = { name: "beta", status: "down" as const, uptime24h: 0.99, avgLatency24h: 10 };
  expect(compareMonitors("status", a, b)).toBeGreaterThan(0);
  expect(compareMonitors("status", b, a)).toBeLessThan(0);
  expect(compareMonitors("uptime", a, b)).toBeLessThan(0);
  expect(compareMonitors("latency", a, b)).toBeGreaterThan(0);
  expect(compareMonitors("name", a, b)).toBeLessThan(0);
  // Missing latency sorts last instead of crashing the comparator.
  expect(compareMonitors("latency", { ...a, avgLatency24h: undefined }, b)).toBeGreaterThan(0);
});

test("toggleValue adds or removes exactly one entry", () => {
  expect(toggleValue(["a"], "b")).toEqual(["a", "b"]);
  expect(toggleValue(["a", "b"], "a")).toEqual(["b"]);
  expect(toggleValue([], 1)).toEqual([1]);
});
