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
