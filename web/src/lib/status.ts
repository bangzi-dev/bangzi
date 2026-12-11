import type { MonitorState, UptimeBucket } from "./types";

export type Status = "up" | "down" | "degraded" | "pending";

const RANK: Record<Status, number> = { down: 0, degraded: 1, pending: 2, up: 3 };

// The aggregate reads the current states of the locations the monitor is
// attached to (`probeIds`) only — a state left behind by a detached location
// must not count, the same set the backend verdict and the 24h uptime use.
// A bound location that has not reported yet counts as pending, again as in
// the backend verdict. The trailing 24h uptime is history shown alongside;
// it does not hold the badge yellow after every location is back (that
// stuck for up to a day, until the failed checks aged out of the window).
//
// Partial failures read degraded under every alert policy: the policy
// decides when a message is sent, the console still shows where a location
// is down. The one escalation the policy does drive is quorum: once enough
// locations are down that the aggregate alert fires, the monitor reads down
// rather than degraded.
export function aggregateStatus(states: MonitorState[], probeIds?: string[], probePolicy?: string): Status {
  const bound = probeIds && probeIds.length > 0 ? probeIds : states.map((state) => state.probeId);
  if (bound.length === 0) return "pending";
  const byProbe = new Map(states.map((state) => [state.probeId, state]));
  let up = 0;
  let down = 0;
  let pending = 0;
  for (const id of bound) {
    const state = byProbe.get(id);
    if (state === undefined || state.status === "pending") pending++;
    else if (state.status === "down") down++;
    else up++;
  }
  if (up === 0 && down === 0) return "pending";
  const quorum = quorumOf(probePolicy);
  const downThreshold = quorum > 0 ? Math.min(quorum, bound.length) : bound.length;
  if (down >= downThreshold) return "down";
  if (down > 0 || pending > 0) return "degraded";
  return "up";
}

// The N of a "quorum:N" policy, or 0 for the other policies. An invalid N
// falls back to no quorum, matching the scheduler's fallback to "any".
function quorumOf(probePolicy?: string): number {
  if (!probePolicy) return 0;
  const match = /^quorum:(\d+)$/i.exec(probePolicy.trim());
  if (!match) return 0;
  const count = Number.parseInt(match[1], 10);
  return count >= 2 ? count : 0;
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

// The current up streak over the locations the monitor is attached to,
// meaningful only while every one of them is up, and as long as the location
// that came back last. Keyed on the locations' states rather than the
// aggregate: the streak answers "how long has everywhere been up", which is
// exactly what the aggregate summarises.
export function upForSeconds(states: MonitorState[], probeIds: string[], now: number): number | undefined {
  if (probeIds.length === 0) return undefined;
  const byProbe = new Map(states.map((state) => [state.probeId, state]));
  const since: number[] = [];
  for (const id of probeIds) {
    const state = byProbe.get(id);
    if (state === undefined || state.status !== "up" || state.upSince === undefined) return undefined;
    const parsed = Date.parse(state.upSince);
    if (Number.isNaN(parsed)) return undefined;
    since.push(parsed);
  }
  return (now - Math.max(...since)) / 1000;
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
