import type { MonitorState, UptimeBucket } from "./types";

export type Status = "up" | "down" | "degraded" | "pending";

const RANK: Record<Status, number> = { down: 0, degraded: 1, pending: 2, up: 3 };

// Below this 24h availability a monitor that is currently up still reads as unstable.
const FLAPPING_UPTIME = 0.999;

export function aggregateStatus(states: MonitorState[], uptime24h?: number): Status {
  if (states.length === 0) return "pending";
  const down = states.filter((state) => state.status === "down").length;
  const pending = states.filter((state) => state.status === "pending").length;
  if (pending === states.length) return "pending";
  if (down === states.length) return "down";
  if (down > 0 || pending > 0) return "degraded";
  if (uptime24h !== undefined && uptime24h < FLAPPING_UPTIME) return "degraded";
  return "up";
}

export function bucketStatus(bucket: UptimeBucket): Status {
  if (bucket.total === 0) return "pending";
  if (bucket.ok === bucket.total) return "up";
  if (bucket.uptimeRatio >= 0.5) return "degraded";
  return "down";
}

export function statusRank(status: Status): number {
  return RANK[status];
}

export function isOngoing(incident: { resolvedAt?: string }): boolean {
  return !incident.resolvedAt;
}

// The current up streak, meaningful only while every location is up, and as
// long as the location that came back last.
export function upForSeconds(states: MonitorState[], status: Status, now: number): number | undefined {
  if (status !== "up" || states.length === 0) return undefined;
  const since = states.map((state) => state.upSince);
  if (since.some((value) => value === undefined)) return undefined;
  const latest = Math.max(...since.map((value) => Date.parse(value as string)));
  if (Number.isNaN(latest)) return undefined;
  return (now - latest) / 1000;
}

export type MonitorSort = "status" | "uptime" | "latency" | "name";

export interface SortableMonitor {
  name: string;
  uptime24h?: number;
  avgLatency24h?: number;
}

/** Ordering for monitor lists, shared by the overview and the monitors page
 * so the same sort choice means the same thing in both places. */
export function compareMonitors(
  sort: MonitorSort,
  a: SortableMonitor & { status: Status },
  b: SortableMonitor & { status: Status },
): number {
  if (sort === "status") return statusRank(a.status) - statusRank(b.status) || a.name.localeCompare(b.name);
  if (sort === "uptime") return (a.uptime24h ?? 0) - (b.uptime24h ?? 0) || a.name.localeCompare(b.name);
  if (sort === "latency") return (a.avgLatency24h ?? Infinity) - (b.avgLatency24h ?? Infinity);
  return a.name.localeCompare(b.name);
}
