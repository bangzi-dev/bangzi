import { expect, test } from "bun:test";
import {
  aggregateStatus,
  bucketStatus,
  failureSegments,
  incidentSegments,
  isOngoing,
  latencyDomainMax,
  statusRank,
  toResponsePoints,
  type ResponsePoint,
} from "@/lib/status";
import type { CheckResult, MonitorState, UptimeBucket } from "@/lib/types";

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

test("reads as up as soon as every location is back, whatever the 24h history", () => {
  const recovered = (iso: string, probeId = "local"): MonitorState => ({ ...state("up", probeId), upSince: iso });
  // Just recovered at one location: up immediately. The 24h uptime is history
  // shown alongside the status; it must not hold the badge degraded until the
  // failed checks age out of the window (the old flapping rule).
  expect(aggregateStatus([recovered("2026-05-06T12:09:00Z")])).toBe("up");
  expect(aggregateStatus([recovered("2026-05-06T08:00:00Z"), recovered("2026-05-06T12:09:00Z", "b")])).toBe("up");
});

test("only the locations the monitor is attached to count", () => {
  const probes = ["a", "b"];
  // A down state from a detached location must not hold the monitor degraded.
  expect(aggregateStatus([state("up", "a"), state("down", "stale")], ["a"])).toBe("up");
  // A bound location that has not reported yet counts as pending.
  expect(aggregateStatus([state("up", "a")], probes)).toBe("degraded");
  expect(aggregateStatus([], probes)).toBe("pending");
  // Without a probe list the states themselves are the bound set.
  expect(aggregateStatus([state("up", "a"), state("down", "b")], [])).toBe("degraded");
});

test("a met quorum reads down, an unmet one stays degraded, as the verdict does", () => {
  const probes = ["a", "b", "c"];
  const twoDown = [state("down", "a"), state("down", "b"), state("up", "c")];
  expect(aggregateStatus(twoDown, probes, "quorum:2")).toBe("down");
  expect(aggregateStatus(twoDown, probes, "all")).toBe("degraded");
  expect(aggregateStatus(twoDown, probes, "any")).toBe("degraded");
  expect(aggregateStatus([state("down", "a"), state("up", "b"), state("up", "c")], probes, "quorum:2")).toBe(
    "degraded",
  );
  // A quorum beyond the location count clamps to all of them, like the backend.
  expect(aggregateStatus([state("down", "a")], ["a"], "quorum:3")).toBe("down");
  // Parsing follows the backend: surrounding space and case are insignificant,
  // an unusable count falls back to no quorum.
  expect(aggregateStatus(twoDown, probes, " QUORUM:2 ")).toBe("down");
  expect(aggregateStatus(twoDown, probes, "quorum:1")).toBe("degraded");
  expect(aggregateStatus(twoDown, probes, "quorum:many")).toBe("degraded");
});

test("toResponsePoints puts success and failure latencies in separate fields", () => {
  const result = (over: Partial<CheckResult>): CheckResult => ({
    id: 1,
    monitorId: 1,
    probeId: "local",
    at: "2026-05-06T12:00:00Z",
    ok: true,
    message: "",
    ...over,
  });
  const labels = new Map([["local", "本地 · 机房"]]);
  const points = toResponsePoints(
    [
      result({ id: 2, at: "2026-05-06T12:01:00Z", ok: false, latencyMs: 1, message: "lookup failed" }),
      result({ id: 1, latencyMs: 120 }),
      result({ id: 3, at: "2026-05-06T12:02:00Z", ok: false, statusCode: 503 }),
      result({ id: 4, at: "not-a-date", latencyMs: 5 }),
    ],
    labels,
  );
  // Sorted by time; the no-latency failure and the bad timestamp are dropped.
  expect(points.map((point) => point.ok)).toEqual([true, false]);
  expect(points[0]).toMatchObject({ latencyMs: 120, failLatencyMs: null, markerY: null, probeLabel: "本地 · 机房" });
  expect(points[1]).toMatchObject({ latencyMs: null, failLatencyMs: 1, markerY: 1, message: "lookup failed" });
});

test("incidentSegments clips to the window and merges overlaps", () => {
  const start = Date.parse("2026-05-06T12:00:00Z");
  const end = Date.parse("2026-05-06T13:00:00Z");
  const at = (iso: string) => Date.parse(iso);
  expect(
    incidentSegments(
      [
        { startedAt: "2026-05-06T11:50:00Z", resolvedAt: "2026-05-06T12:10:00Z", probeId: "a" },
        { startedAt: "2026-05-06T12:05:00Z", resolvedAt: "2026-05-06T12:20:00Z", probeId: "b" },
        { startedAt: "2026-05-06T12:30:00Z", probeId: "a" },
        { startedAt: "2026-05-06T14:00:00Z", resolvedAt: "2026-05-06T14:10:00Z", probeId: "a" },
      ],
      start,
      end,
    ),
  ).toEqual([
    { start: at("2026-05-06T12:00:00Z"), end: at("2026-05-06T12:20:00Z") },
    { start: at("2026-05-06T12:30:00Z"), end },
  ]);
  // A probe filter keeps only that location's span.
  expect(
    incidentSegments(
      [{ startedAt: "2026-05-06T12:05:00Z", resolvedAt: "2026-05-06T12:20:00Z", probeId: "b" }],
      start,
      end,
      "a",
    ),
  ).toEqual([]);
});

test("latencyDomainMax caps the axis near the 99th percentile of successes", () => {
  const at = Date.parse("2026-05-06T12:00:00Z");
  const point = (latencyMs: number | null, ok = true) => ({
    at,
    ok,
    latencyMs,
    failLatencyMs: ok ? null : latencyMs,
    markerY: ok ? null : 1,
    probeId: "local",
  });
  const points = [...Array.from({ length: 100 }, (_, i) => point(100 + i)), point(null, false), point(5000)];
  // 101 successes: p99 index 99 -> 199ms, stretched by a quarter. The 5000ms
  // outlier and the failure do not move it.
  expect(latencyDomainMax(points)).toBeCloseTo(199 * 1.25);
  expect(latencyDomainMax([point(null, false)])).toBeUndefined();
  expect(latencyDomainMax([])).toBeUndefined();
});

test("failureSegments shades each failed stretch between the surrounding successes", () => {
  const at = (min: number) => Date.parse("2026-05-06T12:00:00Z") + min * 60_000;
  const point = (min: number, ok: boolean): ResponsePoint => ({
    at: at(min),
    ok,
    latencyMs: ok ? 100 : null,
    failLatencyMs: ok ? null : 900,
    markerY: ok ? null : 1,
    probeId: "local",
  });
  // A three-check outage between successes shades from the midpoint before
  // it to the midpoint after it.
  expect(failureSegments([point(0, true), point(1, false), point(2, false), point(3, false), point(4, true)])).toEqual([
    { start: at(0) + 30_000, end: at(3) + 30_000 },
  ]);
  // An isolated failed check still gets a strip one interval wide.
  expect(failureSegments([point(0, true), point(1, false), point(2, true)])).toEqual([
    { start: at(0) + 30_000, end: at(1) + 30_000 },
  ]);
  // Leading and trailing runs clamp to the edge of the plotted domain.
  expect(failureSegments([point(0, false), point(1, false), point(2, true)])).toEqual([
    { start: at(0), end: at(1) + 30_000 },
  ]);
  expect(failureSegments([point(0, true), point(1, false), point(2, false)])).toEqual([
    { start: at(0) + 30_000, end: at(2) },
  ]);
  expect(failureSegments([point(0, true), point(1, true)])).toEqual([]);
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
  const up = (iso?: string, probeId = "local"): MonitorState => ({ ...state("up", probeId), upSince: iso });
  // Every bound location must be up with an upSince, and the streak is the
  // shortest one. Keyed on the locations' states, not the aggregate status.
  expect(upForSeconds([up("2026-05-06T12:00:00Z", "a"), up("2026-05-06T12:05:00Z", "b")], ["a", "b"], now)).toBe(300);
  expect(upForSeconds([up()], ["local"], now)).toBeUndefined();
  expect(upForSeconds([state("down")], ["local"], now)).toBeUndefined();
  expect(upForSeconds([], ["local"], now)).toBeUndefined();
  // A bound location that has not reported breaks the streak; a detached
  // location's state does not.
  expect(upForSeconds([up("2026-05-06T12:00:00Z", "a")], ["a", "b"], now)).toBeUndefined();
  expect(upForSeconds([up("2026-05-06T12:00:00Z", "a"), state("down", "stale")], ["a"], now)).toBe(600);
  expect(upForSeconds([up("not-a-date", "a")], ["a"], now)).toBeUndefined();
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
