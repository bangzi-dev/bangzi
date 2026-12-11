import type { CheckPhases, CheckResult, Incident, MonitorState, UptimeBucket } from "./types";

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

/** One check on the response-time chart. A successful check carries its
 * latency in `latencyMs`, a failed one in `failLatencyMs`; the two never
 * share a field, so the success line breaks at failures instead of
 * bridging them, and a fast failure (1ms DNS error) is not drawn as the
 * fastest success on the chart. */
export interface ResponsePoint {
  at: number;
  ok: boolean;
  latencyMs: number | null;
  failLatencyMs: number | null;
  /** Anchor value on the hidden fail axis (1 for a failed check). No marker
   * is drawn at it; the series exists so the axis scale — and with it the
   * failure bands mounted on that axis — survives windows with no
   * successful check at all. */
  markerY: number | null;
  statusCode?: number;
  message?: string;
  probeId: string;
  probeLabel?: string;
  phases?: CheckPhases;
}

export function toResponsePoints(
  results: readonly CheckResult[],
  probeLabels?: ReadonlyMap<string, string>,
): ResponsePoint[] {
  const points: ResponsePoint[] = [];
  for (const result of results) {
    if (result.latencyMs === undefined) continue;
    const at = Date.parse(result.at);
    if (Number.isNaN(at)) continue;
    points.push({
      at,
      ok: result.ok,
      latencyMs: result.ok ? result.latencyMs : null,
      failLatencyMs: result.ok ? null : result.latencyMs,
      markerY: result.ok ? null : 1,
      statusCode: result.statusCode,
      message: result.message || undefined,
      probeId: result.probeId,
      probeLabel: probeLabels?.get(result.probeId),
      phases: result.phases,
    });
  }
  return points.sort((a, b) => a.at - b.at);
}

/** Upper bound for the success-latency axis: the 99th percentile stretched
 * a little, so one slow-but-successful check does not flatten the whole
 * band into the axis. Points above the cap clip at the top of the plot. */
export function latencyDomainMax(points: readonly ResponsePoint[]): number | undefined {
  const latencies = points
    .filter((point) => point.ok && point.latencyMs !== null)
    .map((point) => point.latencyMs as number)
    .sort((a, b) => a - b);
  if (latencies.length === 0) return undefined;
  const p99 = latencies[Math.floor(0.99 * (latencies.length - 1))];
  return p99 * 1.25;
}

export interface IncidentSegment {
  start: number;
  end: number;
}

/** Vertical bands covering runs of failed checks, from the midpoint before
 * the first failure to the midpoint after the last, so a single failed
 * check still shades a visible strip and a run shades the whole stretch
 * the success line breaks across. Works off the points themselves, so it
 * also covers failures that never tripped the retry threshold (and thus
 * have no incident). `points` must be time-sorted, as toResponsePoints
 * returns them. */
export function failureSegments(points: readonly ResponsePoint[]): IncidentSegment[] {
  const segments: IncidentSegment[] = [];
  let runStart: number | null = null;
  let lastFailAt = 0;
  let previousOkAt: number | undefined;
  for (const point of points) {
    if (!point.ok) {
      if (runStart === null) {
        runStart =
          previousOkAt !== undefined
            ? (previousOkAt + point.at) / 2
            : point.at - ((points[1]?.at ?? point.at) - point.at || 60_000) / 2;
      }
      lastFailAt = point.at;
    } else {
      if (runStart !== null) {
        segments.push({ start: runStart, end: (lastFailAt + point.at) / 2 });
        runStart = null;
      }
      previousOkAt = point.at;
    }
  }
  if (runStart !== null) {
    const last = points[points.length - 1];
    const beforeLast = points[points.length - 2];
    const step = beforeLast ? last.at - beforeLast.at : 60_000;
    segments.push({ start: runStart, end: lastFailAt + (step > 0 ? step / 2 : 60_000) });
  }
  // Clamp to the plotted domain: a band that starts before the first point
  // (a leading run) is dropped by the chart instead of drawn from the edge.
  const firstAt = points[0]?.at;
  const lastAt = points[points.length - 1]?.at;
  if (firstAt === undefined || lastAt === undefined) return [];
  return segments
    .map((segment) => ({ start: Math.max(segment.start, firstAt), end: Math.min(segment.end, lastAt) }))
    .filter((segment) => segment.end > segment.start);
}

/** Incident spans clipped to [startMs, endMs] and merged where they overlap
 * (several locations down at once is one shaded stretch, not darker and
 * darker). An unresolved incident runs to the end of the window. */
export function incidentSegments(
  incidents: readonly Pick<Incident, "startedAt" | "resolvedAt" | "probeId">[],
  startMs: number,
  endMs: number,
  probeId?: string,
): IncidentSegment[] {
  const clipped: IncidentSegment[] = [];
  for (const incident of incidents) {
    if (probeId !== undefined && incident.probeId !== probeId) continue;
    const start = Date.parse(incident.startedAt);
    if (Number.isNaN(start)) continue;
    const parsedEnd = incident.resolvedAt ? Date.parse(incident.resolvedAt) : Number.NaN;
    const end = Number.isNaN(parsedEnd) ? endMs : parsedEnd;
    const from = Math.max(start, startMs);
    const to = Math.min(end, endMs);
    if (to > from) clipped.push({ start: from, end: to });
  }
  clipped.sort((a, b) => a.start - b.start);
  const merged: IncidentSegment[] = [];
  for (const segment of clipped) {
    const last = merged[merged.length - 1];
    if (last && segment.start <= last.end) {
      last.end = Math.max(last.end, segment.end);
    } else {
      merged.push({ ...segment });
    }
  }
  return merged;
}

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
