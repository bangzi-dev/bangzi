import { ChevronRight, MoreHorizontal, Pause, Pencil, Play, Send, ShieldAlert } from "lucide-react";
import { Area, ComposedChart, CartesianGrid, ReferenceArea, Scatter, XAxis, YAxis } from "recharts";
import { useMemo, useRef, useState } from "react";
import { MonitorForm } from "@/components/monitor-form";
import { Panel } from "@/components/panel";
import { EmptyBlock, ErrorBlock, LoadingBlock } from "@/components/states";
import { StatusBadge, StatusDot } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { ChartContainer, ChartTooltip, type ChartConfig } from "@/components/ui/chart";
import { Chip } from "@/components/chip";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { FieldError as FieldErrorMessage } from "@/components/ui/field";
import { Switch } from "@/components/ui/switch";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import {
  EMPTY,
  formatDateTime,
  formatDuration,
  formatInterval,
  formatLatency,
  formatPercent,
  formatRelativeTime,
  formatTime,
} from "@/lib/format";
import { RouteLink } from "@/components/route-link";
import {
  aggregateStatus,
  failureSegments,
  incidentSegments,
  latencyDomainMax,
  toResponsePoints,
  upForSeconds,
  type IncidentSegment,
  type ResponsePoint,
} from "@/lib/status";
import { monitorKindLabel } from "@/lib/kind-label";
import { KindIcon } from "@/components/kind-icon";
import type { AvailabilityRow, CheckPhases, TimeRange } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { useQueryClient } from "@tanstack/react-query";
import { useDashboardQuery } from "@/lib/queries/dashboard";
import {
  invalidateMonitorQueries,
  MONITOR_POLL_MS,
  useMonitorAvailabilityQuery,
  useMonitorIncidentsQuery,
  useMonitorQuery,
  useMonitorResultsQuery,
} from "@/lib/queries/monitors";
import { useProbesQuery } from "@/lib/queries/settings";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

// Radix Select reserves the empty string, so "no filter" needs its own sentinel value.
const ALL_LOCATIONS = "all";
const RANGE_LABELS: Record<TimeRange, "hour" | "day" | "week" | "month"> = {
  "1h": "hour",
  "24h": "day",
  "7d": "week",
  "30d": "month",
};
const RANGE_KEYS: TimeRange[] = ["1h", "24h", "7d", "30d"];

const PHASES: ReadonlyArray<{
  key: keyof CheckPhases;
  label: "monitors.phase.dns" | "monitors.phase.connect" | "monitors.phase.tls" | "monitors.phase.transfer";
  color: string;
}> = [
  { key: "dnsMs", label: "monitors.phase.dns", color: "var(--chart-5)" },
  { key: "connectMs", label: "monitors.phase.connect", color: "var(--chart-2)" },
  { key: "tlsMs", label: "monitors.phase.tls", color: "var(--brand)" },
  { key: "transferMs", label: "monitors.phase.transfer", color: "var(--up)" },
];

function ResponseTooltip({
  active,
  payload,
}: {
  active?: boolean;
  payload?: ReadonlyArray<{ payload?: ResponsePoint }>;
}) {
  const { t, locale } = useI18n();
  const point = payload?.[0]?.payload;
  if (!active || !point) return null;
  const rows = PHASES.filter((phase) => point.phases?.[phase.key] !== undefined);
  const latency = point.ok ? point.latencyMs : point.failLatencyMs;
  return (
    <div className="min-w-52 rounded-lg bg-popover p-3 text-xs shadow-md ring-1 ring-foreground/10">
      <p className="text-muted-foreground">{formatDateTime(new Date(point.at).toISOString(), locale)}</p>
      <p className="mt-1 flex items-center gap-1.5 font-medium">
        <span className="size-2 rounded-full" style={{ backgroundColor: point.ok ? "var(--up)" : "var(--down)" }} />
        {point.ok ? t("status.up") : t("status.down")}
        {point.statusCode ? <span className="num text-muted-foreground">HTTP {point.statusCode}</span> : null}
        {point.probeLabel ? <span className="text-muted-foreground">{point.probeLabel}</span> : null}
      </p>
      <p className="num mt-1 text-lg font-semibold">{formatLatency(latency ?? undefined)}</p>
      <p className="text-muted-foreground">{point.ok ? t("monitors.total") : t("monitors.failedAfter")}</p>
      {point.message ? <p className="mt-1 break-words text-muted-foreground">{point.message}</p> : null}
      {rows.length > 0 ? (
        <dl className="mt-2 space-y-1">
          {rows.map((phase) => (
            <div key={phase.key} className="flex items-center justify-between gap-6">
              <dt className="flex items-center gap-1.5 text-muted-foreground">
                <span className="size-2 rounded-full" style={{ backgroundColor: phase.color }} />
                {t(phase.label)}
              </dt>
              <dd className="num">{formatLatency(point.phases?.[phase.key])}</dd>
            </div>
          ))}
        </dl>
      ) : null}
    </div>
  );
}

function Stat({ label, value, numeric = false }: { label: string; value: string; numeric?: boolean }) {
  return (
    <Panel className="gap-2 p-5">
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className={numeric ? "stat-num text-2xl font-semibold" : "num text-2xl font-semibold tracking-tight"}>
        {value}
      </span>
    </Panel>
  );
}

function dayStart(value: string, addDay: boolean): string | undefined {
  if (value === "") return undefined;
  const [year, month, day] = value.split("-").map(Number);
  if (!year || !month || !day) return undefined;
  const at = Date.UTC(year, month - 1, day + (addDay ? 1 : 0));
  return new Date(at).toISOString();
}

export function MonitorDetailPage({ id }: { id: number }) {
  const { t, locale } = useI18n();
  const [range, setRange] = useState<TimeRange>("24h");
  const [probeId, setProbeId] = useState(ALL_LOCATIONS);
  const [customFrom, setCustomFrom] = useState("");
  const [customTo, setCustomTo] = useState("");
  const [appliedRange, setAppliedRange] = useState<{ from?: string; to?: string }>({});
  const [formOpen, setFormOpen] = useState(false);
  const [testBusy, setTestBusy] = useState(false);
  const [toggleBusy, setToggleBusy] = useState(false);
  const [rangeError, setRangeError] = useState(false);
  const [onlyOpen, setOnlyOpen] = useState(false);
  const [incidentLimit, setIncidentLimit] = useState(20);
  const incidentsRef = useRef<HTMLDivElement>(null);

  const selectedProbe = probeId === ALL_LOCATIONS ? undefined : probeId;

  const queryClient = useQueryClient();
  const monitorQuery = useMonitorQuery(id);
  const dashboard = useDashboardQuery();
  const probesQuery = useProbesQuery();
  const results = useMonitorResultsQuery(id, selectedProbe, range, MONITOR_POLL_MS);
  const incidents = useMonitorIncidentsQuery(id);
  const availability = useMonitorAvailabilityQuery(id, selectedProbe, appliedRange, MONITOR_POLL_MS);
  const detailError = monitorQuery.error ?? dashboard.error ?? probesQuery.error;
  const refetchDetail = () => {
    void monitorQuery.refetch();
    void dashboard.refetch();
    void probesQuery.refetch();
  };

  const monitor = monitorQuery.data;
  const card = dashboard.data?.monitors.find((item) => item.id === id);
  const probes = probesQuery.data ?? [];
  const states = card?.states ?? [];
  const probeIds = card?.probeIds ?? monitor?.probeIds ?? [];
  const status = aggregateStatus(states, probeIds, card?.probePolicy ?? monitor?.probePolicy);
  const now = Date.now();
  const upForSec = upForSeconds(states, probeIds, now);
  const lastCheckAt = states.reduce<string | undefined>(
    (latest, state) => (state.lastCheckAt && (!latest || state.lastCheckAt > latest) ? state.lastCheckAt : latest),
    undefined,
  );

  const probeOptions = useMemo(() => {
    const ids = new Set<string>(monitor?.probeIds ?? []);
    for (const state of states) ids.add(state.probeId);
    return [...ids].map((probeId) => {
      const probe = probes.find((item) => item.id === probeId);
      return { value: probeId, label: probe ? `${probe.name} · ${probe.location}` : probeId };
    });
  }, [monitor, states, probes]);

  const points = useMemo<ResponsePoint[]>(() => {
    const labels = new Map(probeOptions.map((option) => [option.value, option.label]));
    return toResponsePoints(results.data ?? [], labels);
  }, [results.data, probeOptions]);

  // Vertical bands over failed stretches, drawn from the points themselves
  // so sub-threshold failures shade too, not only recorded incidents.
  const segments = useMemo<IncidentSegment[]>(() => failureSegments(points), [points]);
  const incidentCount = useMemo(() => {
    if (points.length === 0) return 0;
    return incidentSegments(incidents.data ?? [], points[0].at, points[points.length - 1].at, selectedProbe).length;
  }, [incidents.data, points, selectedProbe]);
  const okCount = points.filter((point) => point.ok).length;
  const yMax = latencyDomainMax(points);

  const chartConfig: ChartConfig = { latencyMs: { label: t("monitors.latency"), color: "var(--chart-latency)" } };

  const rows: AvailabilityRow[] = useMemo(() => {
    const preset = availability.data?.rows ?? [];
    return availability.data?.custom ? [...preset, availability.data.custom] : preset;
  }, [availability.data]);

  const allTime = rows.find((row) => row.key === "all");

  const sendTestAlert = async () => {
    setTestBusy(true);
    try {
      const result = await api.testMonitorAlert(id);
      if (result.ok) toast(result.message);
      else toast.error(result.message);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setTestBusy(false);
    }
  };

  const toggleEnabled = async (enabled: boolean) => {
    setToggleBusy(true);
    try {
      await api.setMonitorEnabled(id, enabled);
      toast(enabled ? t("monitors.resumedToast") : t("monitors.pausedToast"));
      void invalidateMonitorQueries(queryClient, id);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setToggleBusy(false);
    }
  };

  const calculate = () => {
    const from = dayStart(customFrom, false);
    const to = dayStart(customTo, true);
    if (!from || !to || from >= to) {
      setRangeError(true);
      return;
    }
    setRangeError(false);
    setAppliedRange({ from, to });
  };

  const allIncidents = incidents.data ?? [];
  const visibleIncidents = (onlyOpen ? allIncidents.filter((incident) => !incident.resolvedAt) : allIncidents).slice(
    0,
    incidentLimit,
  );

  // The header is one grouped block (breadcrumb, identity, actions) so the
  // gaps inside it stay tight and even instead of inheriting the page-wide
  // rhythm. Identity left, actions right on the title's baseline: the
  // actions used to sit on their own row under the title, outside the
  // status-dot column, as one filled, one outlined and two ghost buttons.
  // Now every secondary action is the same outline pill, and on a narrow
  // screen the row wraps under the title instead of squeezing it.
  const statusTone =
    monitor && !monitor.enabled
      ? "text-degraded"
      : status === "down"
        ? "text-down"
        : status === "degraded"
          ? "text-degraded"
          : status === "up"
            ? "text-up"
            : undefined;

  return (
    <>
      <div className="space-y-3">
        <nav aria-label="Breadcrumb" className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <RouteLink route={{ name: "monitors" }} className="transition-colors hover:text-foreground">
            {t("monitors.title")}
          </RouteLink>
          <ChevronRight className="size-3.5" />
          <span className="truncate text-foreground">{monitor?.name ?? t("monitors.details")}</span>
        </nav>

        <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
          <div className="flex min-w-0 items-start gap-3">
            <StatusDot status={status} paused={monitor !== undefined && !monitor.enabled} className="mt-0.5 size-9" />
            <div className="min-w-0">
              <h1 className="truncate text-2xl leading-tight font-semibold tracking-tight">
                {monitor?.name ?? t("monitors.details")}
              </h1>
              {monitor ? (
                <p className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted-foreground">
                  <span className={cn("font-medium", statusTone)}>
                    {monitor.enabled ? t(`status.${status}`) : t("monitors.paused")}
                  </span>
                  <span aria-hidden>·</span>
                  <span>{t("monitors.checkedEvery", { interval: formatInterval(monitor.intervalSec) })}</span>
                  <span aria-hidden>·</span>
                  <span className="inline-flex items-center gap-1">
                    <KindIcon kind={monitor.kind} />
                    {monitorKindLabel(t, monitor.kind)}
                  </span>
                </p>
              ) : null}
              {monitor?.target ? (
                <p className="mt-1 truncate font-mono text-xs text-muted-foreground" title={monitor.target}>
                  {monitor.target}
                </p>
              ) : null}
              {monitor && monitor.tags.length > 0 ? (
                <p className="mt-2 flex flex-wrap gap-1">
                  {monitor.tags.map((tag) => (
                    <Chip key={tag}>{tag}</Chip>
                  ))}
                </p>
              ) : null}
            </div>
          </div>

          {monitor ? (
            <div className="flex shrink-0 flex-wrap items-center gap-2 pt-1">
              <Button size="sm" onClick={() => setFormOpen(true)}>
                <Pencil />
                {t("monitors.configure")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={toggleBusy}
                onClick={() => void toggleEnabled(!monitor.enabled)}
              >
                {monitor.enabled ? <Pause /> : <Play />}
                {monitor.enabled ? t("monitors.pause") : t("monitors.resume")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => incidentsRef.current?.scrollIntoView({ behavior: "smooth", block: "start" })}
              >
                <ShieldAlert />
                {t("monitors.incidents")}
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={<Button variant="outline" size="sm" aria-label={t("monitors.moreActions")} />}
                >
                  <MoreHorizontal />
                  {t("monitors.moreActions")}
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem disabled={testBusy} onClick={() => void sendTestAlert()}>
                    <Send />
                    {t("monitors.sendTestAlert")}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          ) : null}
        </div>
      </div>

      {detailError ? <ErrorBlock error={detailError} onRetry={refetchDetail} /> : null}
      {monitorQuery.isPending ? <LoadingBlock rows={4} /> : null}

      {monitor ? (
        <>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 sm:gap-4">
            <Stat
              label={t("monitors.currentlyUpFor")}
              value={upForSec === undefined ? EMPTY : formatDuration(upForSec, locale)}
            />
            <Stat label={t("monitors.lastCheckedAt")} value={formatRelativeTime(lastCheckAt, now, locale)} />
            <Stat label={t("monitors.incidents")} value={allTime ? String(allTime.incidents) : EMPTY} numeric />
          </div>

          <Panel>
            <CardHeader>
              <CardTitle>{t("monitors.responseTimes")}</CardTitle>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <label htmlFor="detail-probe" className="text-xs text-muted-foreground">
                    {t("monitors.location")}
                  </label>
                  <Select value={probeId} onValueChange={(value) => value && setProbeId(value)}>
                    <SelectTrigger id="detail-probe" className="w-48" aria-label={t("monitors.location")}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={ALL_LOCATIONS}>{t("monitors.allLocations")}</SelectItem>
                      {probeOptions.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <Tabs value={range} onValueChange={(value) => setRange(value as TimeRange)}>
                  <TabsList>
                    {RANGE_KEYS.map((key) => (
                      <TabsTrigger key={key} value={key}>
                        {t(`monitors.range.${RANGE_LABELS[key]}`)}
                      </TabsTrigger>
                    ))}
                  </TabsList>
                </Tabs>
              </div>

              {points.length > 0 ? (
                <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                  <span className="inline-flex items-center gap-1.5">
                    <span className="size-2 rounded-full" style={{ backgroundColor: "var(--up)" }} />
                    {t("status.up")} <span className="num">{okCount}</span>
                  </span>
                  <span className="inline-flex items-center gap-1.5">
                    <span className="size-2 rounded-full" style={{ backgroundColor: "var(--down)" }} />
                    {t("status.down")} <span className="num">{points.length - okCount}</span>
                  </span>
                  <span className="inline-flex items-center gap-1.5">
                    {t("monitors.incidents")} <span className="num">{incidentCount}</span>
                  </span>
                </p>
              ) : null}

              {results.error ? <ErrorBlock error={results.error} onRetry={() => void results.refetch()} /> : null}

              {results.isPending ? (
                <LoadingBlock rows={2} />
              ) : points.length === 0 ? (
                <EmptyBlock
                  message={(results.data ?? []).length > 0 ? t("monitors.noLatencyData") : t("monitors.noResults")}
                />
              ) : (
                <ChartContainer config={chartConfig} className="aspect-auto h-[250px] w-full">
                  <ComposedChart data={points} margin={{ left: 12, right: 12 }}>
                    <defs>
                      <linearGradient id="fillLatency" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="5%" stopColor="var(--color-latencyMs)" stopOpacity={0.8} />
                        <stop offset="95%" stopColor="var(--color-latencyMs)" stopOpacity={0.1} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid vertical={false} />
                    <XAxis
                      dataKey="at"
                      type="number"
                      scale="time"
                      domain={["dataMin", "dataMax"]}
                      tickCount={7}
                      tickLine={false}
                      axisLine={false}
                      tickMargin={8}
                      tickFormatter={(value: number) =>
                        range === "7d" || range === "30d"
                          ? new Date(value).toLocaleDateString(locale, { month: "short", day: "numeric" })
                          : formatTime(new Date(value).toISOString(), locale)
                      }
                    />
                    <YAxis
                      yAxisId="latency"
                      width={44}
                      domain={[0, yMax ?? 1000]}
                      tickLine={false}
                      axisLine={false}
                      tickMargin={4}
                      tickFormatter={(value: number) => formatLatency(value)}
                    />
                    {/* The failure bands mount on this hidden axis: the latency
                        axis has no scale in an all-failure window, which silently
                        drops ReferenceAreas bound to it. */}
                    <YAxis yAxisId="fail" orientation="right" hide type="number" domain={[0, 1.2]} />
                    <ChartTooltip cursor={false} content={<ResponseTooltip />} />
                    {segments.map((segment, index) => (
                      <ReferenceArea
                        key={index}
                        yAxisId="fail"
                        ifOverflow="hidden"
                        x1={segment.start}
                        x2={segment.end}
                        fill="var(--down)"
                        fillOpacity={0.14}
                      />
                    ))}
                    <Area
                      yAxisId="latency"
                      dataKey="latencyMs"
                      type="monotone"
                      connectNulls={false}
                      fill="url(#fillLatency)"
                      stroke="var(--color-latencyMs)"
                      isAnimationActive={false}
                    />
                    {/* Invisible anchor series: without a graphical child the
                        hidden fail axis has no scale in an all-failure window,
                        and the bands bound to it silently vanish. */}
                    <Scatter yAxisId="fail" dataKey="markerY" shape={() => <g />} isAnimationActive={false} />
                  </ComposedChart>
                </ChartContainer>
              )}
            </CardContent>
          </Panel>

          <Panel className="gap-0 py-0">
            <CardHeader className="border-b py-4">
              <CardTitle>{t("monitors.uptime")}</CardTitle>
            </CardHeader>
            {availability.error ? (
              <CardContent className="py-5">
                <ErrorBlock error={availability.error} onRetry={() => void availability.refetch()} />
              </CardContent>
            ) : availability.isPending ? (
              <div className="p-5">
                <LoadingBlock rows={4} variant="table" />
              </div>
            ) : (
              <>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("monitors.timePeriod")}</TableHead>
                      <TableHead>{t("monitors.uptime")}</TableHead>
                      <TableHead>{t("monitors.downtime")}</TableHead>
                      <TableHead>{t("monitors.incidents")}</TableHead>
                      <TableHead>{t("monitors.longestIncident")}</TableHead>
                      <TableHead>{t("monitors.avgIncident")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {rows.map((row) => (
                      <TableRow key={row.key}>
                        <TableCell>
                          {row.key === "custom"
                            ? appliedRange.from && appliedRange.to
                              ? `${formatDateTime(appliedRange.from, locale)} – ${formatDateTime(appliedRange.to, locale)}`
                              : `${customFrom} – ${customTo}`
                            : t(`monitors.period.${row.key}`)}
                        </TableCell>
                        <TableCell className="num">
                          {row.total === 0 ? EMPTY : formatPercent(row.availability, 4, locale)}
                        </TableCell>
                        <TableCell className="num">
                          {row.incidents === 0 ? t("monitors.none") : formatDuration(row.downtimeSec, locale)}
                        </TableCell>
                        <TableCell className="num">{row.incidents}</TableCell>
                        <TableCell className="num">
                          {row.longestIncidentSec === undefined
                            ? t("monitors.none")
                            : formatDuration(row.longestIncidentSec, locale)}
                        </TableCell>
                        <TableCell className="num">
                          {row.avgIncidentSec === undefined
                            ? t("monitors.none")
                            : formatDuration(row.avgIncidentSec, locale)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
                <CardFooter className="flex-wrap gap-2">
                  <label htmlFor="custom-from" className="flex items-center gap-2 text-xs text-muted-foreground">
                    {t("monitors.from")}
                    <Input
                      id="custom-from"
                      type="date"
                      className="w-40"
                      max={customTo || undefined}
                      aria-invalid={rangeError || undefined}
                      value={customFrom}
                      onChange={(event) => setCustomFrom(event.target.value)}
                    />
                  </label>
                  <label htmlFor="custom-to" className="flex items-center gap-2 text-xs text-muted-foreground">
                    {t("monitors.to")}
                    <Input
                      id="custom-to"
                      type="date"
                      className="w-40"
                      min={customFrom || undefined}
                      aria-invalid={rangeError || undefined}
                      value={customTo}
                      onChange={(event) => setCustomTo(event.target.value)}
                    />
                  </label>
                  <Button variant="outline" size="sm" onClick={calculate}>
                    {t("monitors.calculate")}
                  </Button>
                  {appliedRange.from ? (
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        setAppliedRange({});
                        setCustomFrom("");
                        setCustomTo("");
                      }}
                    >
                      {t("monitors.customClear")}
                    </Button>
                  ) : null}
                  {rangeError ? <FieldErrorMessage>{t("monitors.invalidRange")}</FieldErrorMessage> : null}
                </CardFooter>
              </>
            )}
          </Panel>

          {states.length > 0 ? (
            <Panel className="gap-0 py-0">
              <CardHeader className="border-b py-4">
                <CardTitle>{t("monitors.probeStatus")}</CardTitle>
              </CardHeader>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("monitors.probe")}</TableHead>
                    <TableHead>{t("monitors.filterStatus")}</TableHead>
                    <TableHead className="text-right">{t("monitors.latency")}</TableHead>
                    <TableHead>{t("overview.lastCheck")}</TableHead>
                    <TableHead>{t("monitors.message")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {states.map((state) => (
                    <TableRow key={`${state.monitorId}-${state.probeId}`}>
                      <TableCell className="font-mono text-xs">{state.probeId}</TableCell>
                      <TableCell>
                        <StatusBadge status={state.status} />
                      </TableCell>
                      <TableCell className="num text-right text-xs">{formatLatency(state.lastLatencyMs)}</TableCell>
                      <TableCell className="num text-xs text-muted-foreground">
                        {formatRelativeTime(state.lastCheckAt, now, locale)}
                      </TableCell>
                      <TableCell
                        className="max-w-80 truncate text-xs text-muted-foreground"
                        title={state.lastMessage ?? undefined}
                      >
                        {state.lastMessage ?? ""}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </Panel>
          ) : null}

          <div ref={incidentsRef}>
            <Panel className="gap-0 py-0">
              <CardHeader className="flex-row items-center justify-between border-b py-4">
                <CardTitle>{t("monitors.incidents")}</CardTitle>
                <div className="flex items-center gap-2">
                  <span className="text-xs text-muted-foreground">{t("monitors.onlyOpen")}</span>
                  <Switch
                    checked={onlyOpen}
                    aria-label={t("monitors.onlyOpen")}
                    onCheckedChange={(checked) => {
                      setOnlyOpen(checked);
                      setIncidentLimit(20);
                    }}
                  />
                </div>
              </CardHeader>
              {incidents.error ? (
                <CardContent className="py-5">
                  <ErrorBlock error={incidents.error} onRetry={() => void incidents.refetch()} />
                </CardContent>
              ) : incidents.isPending ? (
                <div className="p-5">
                  <LoadingBlock rows={3} variant="table" />
                </div>
              ) : visibleIncidents.length === 0 ? (
                <CardContent className="py-5">
                  <EmptyBlock message={t("monitors.noIncidents")} />
                </CardContent>
              ) : (
                <>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t("monitors.startedAt")}</TableHead>
                        <TableHead>{t("monitors.resolvedAt")}</TableHead>
                        <TableHead className="text-right">{t("monitors.duration")}</TableHead>
                        <TableHead>{t("monitors.probe")}</TableHead>
                        <TableHead className="text-right">{t("monitors.failures")}</TableHead>
                        <TableHead>{t("monitors.lastError")}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {visibleIncidents.map((incident) => (
                        <TableRow key={incident.id}>
                          <TableCell className="num text-xs">{formatDateTime(incident.startedAt, locale)}</TableCell>
                          <TableCell className="num text-xs">
                            {incident.resolvedAt ? formatDateTime(incident.resolvedAt, locale) : t("overview.ongoing")}
                          </TableCell>
                          <TableCell className="num text-right text-xs">
                            {formatDuration(
                              ((incident.resolvedAt ? Date.parse(incident.resolvedAt) : now) -
                                Date.parse(incident.startedAt)) /
                                1000,
                              locale,
                            )}
                          </TableCell>
                          <TableCell className="font-mono text-xs">{incident.probeId}</TableCell>
                          <TableCell className="num text-right text-xs">{incident.consecutiveFailures}</TableCell>
                          <TableCell
                            className="max-w-64 truncate text-xs text-muted-foreground"
                            title={incident.lastError ?? undefined}
                          >
                            {incident.lastError ?? ""}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                  {(onlyOpen ? allIncidents.filter((incident) => !incident.resolvedAt).length : allIncidents.length) >
                  incidentLimit ? (
                    <div className="flex justify-center border-t border-border/60 py-3">
                      <Button variant="outline" size="sm" onClick={() => setIncidentLimit((limit) => limit + 20)}>
                        {t("monitors.showMore")}
                      </Button>
                    </div>
                  ) : null}
                </>
              )}
            </Panel>
          </div>
        </>
      ) : null}

      {formOpen && monitor ? (
        <MonitorForm
          open={formOpen}
          onOpenChange={setFormOpen}
          monitor={monitor}
          onSaved={() => void invalidateMonitorQueries(queryClient, id)}
        />
      ) : null}
    </>
  );
}
