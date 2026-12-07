import { ArrowLeft, Pencil, Play, RefreshCw, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { Area, AreaChart, Bar, BarChart, CartesianGrid, Cell, XAxis, YAxis } from "recharts";
import { KindTag } from "@/components/kind-tag";
import { MonitorForm } from "@/components/monitor-form";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader } from "@/components/states";
import { StatusBadge, StatusIcon } from "@/components/status-badge";
import { useToast } from "@/components/toast";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { formatDateTime, formatDuration, formatLatency, formatPercent, formatRelativeTime, formatTime } from "@/lib/format";
import { navigate, routeHref } from "@/lib/router";
import { aggregateStatus, bucketStatus, type Status } from "@/lib/status";
import type { TimeRange } from "@/lib/types";
import { useAsync } from "@/lib/use-async";
import { useI18n } from "@/lib/use-i18n";
import { useTick } from "@/lib/use-tick";
import { errorMessage } from "@/lib/utils";

const POLL_MS = 20000;
// Radix Select reserves the empty string, so "no filter" needs its own sentinel value.
const ALL_LOCATIONS = "all";
const RANGES: Record<TimeRange, { seconds: number; bucketSec: number }> = {
  "1h": { seconds: 3600, bucketSec: 60 },
  "24h": { seconds: 86400, bucketSec: 900 },
  "7d": { seconds: 604800, bucketSec: 3600 },
  "30d": { seconds: 2592000, bucketSec: 21600 },
};
const RANGE_KEYS: TimeRange[] = ["1h", "24h", "7d", "30d"];
const FILL: Record<Status, string> = {
  up: "var(--up)",
  down: "var(--down)",
  degraded: "var(--degraded)",
  pending: "var(--pending)",
};

export function MonitorDetailPage({ id }: { id: number }) {
  const { t, locale } = useI18n();
  const { toast } = useToast();
  const [range, setRange] = useState<TimeRange>("24h");
  const [probeId, setProbeId] = useState(ALL_LOCATIONS);
  const [tick, refresh] = useTick(POLL_MS);
  const [formOpen, setFormOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  const selectedProbe = probeId === ALL_LOCATIONS ? undefined : probeId;

  const timeWindow = useMemo(() => {
    const to = new Date();
    const from = new Date(to.getTime() - RANGES[range].seconds * 1000);
    return { from: from.toISOString(), to: to.toISOString(), bucketSec: RANGES[range].bucketSec };
  }, [range, tick]);

  const detail = useAsync(() => Promise.all([api.monitor(id), api.dashboard()]), [id]);
  const series = useAsync(
    () => api.series(id, { probeId: selectedProbe, ...timeWindow }),
    [id, probeId, timeWindow.from, timeWindow.to, timeWindow.bucketSec],
  );
  const incidents = useAsync(() => api.monitorIncidents(id, 50), [id]);
  const results = useAsync(
    () => api.results(id, { probeId: selectedProbe, from: timeWindow.from, to: timeWindow.to, limit: 50 }),
    [id, probeId, timeWindow.from, timeWindow.to],
  );

  const monitor = detail.data?.[0];
  const card = detail.data?.[1].monitors.find((item) => item.id === id);
  const status = aggregateStatus(card?.states ?? [], card?.uptime24h);
  const buckets = series.data ?? [];

  const probeOptions = useMemo(() => {
    const ids = new Set<string>(monitor?.probeIds ?? []);
    for (const state of card?.states ?? []) ids.add(state.probeId);
    return [...ids];
  }, [monitor, card]);

  const chartConfig: ChartConfig = {
    uptimeRatio: { label: t("monitors.uptime"), color: "var(--up)" },
    avgLatencyMs: { label: t("monitors.latency"), color: "var(--chart-latency)" },
  };

  const runCheck = async () => {
    setBusy(true);
    try {
      await api.checkMonitor(id);
      toast({ title: t("monitors.checkQueued") });
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
    } finally {
      setBusy(false);
    }
  };

  const toggleEnabled = async (enabled: boolean) => {
    setBusy(true);
    try {
      await api.setMonitorEnabled(id, enabled);
      detail.reload();
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    setBusy(true);
    try {
      await api.deleteMonitor(id);
      toast({ title: t("monitors.deleted") });
      navigate({ name: "monitors" });
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
      setBusy(false);
    }
  };

  const reloadAll = () => {
    refresh();
    detail.reload();
    series.reload();
    incidents.reload();
    results.reload();
  };

  return (
    <>
      <PageHeader
        title={monitor?.name ?? t("monitors.details")}
        description={monitor ? `${monitor.kind} · ${monitor.target}` : undefined}
        actions={
          <>
            <Button variant="ghost" size="sm" asChild>
              <a href={routeHref({ name: "monitors" })}>
                <ArrowLeft />
                {t("action.back")}
              </a>
            </Button>
            <Button variant="outline" size="sm" onClick={reloadAll}>
              <RefreshCw />
              {t("action.refresh")}
            </Button>
            <Button variant="outline" size="sm" disabled={busy} onClick={() => void runCheck()}>
              <Play />
              {t("action.checkNow")}
            </Button>
            <Button variant="outline" size="sm" onClick={() => setFormOpen(true)}>
              <Pencil />
              {t("action.edit")}
            </Button>
            <Button variant="outline" size="sm" onClick={() => setDeleteOpen(true)}>
              <Trash2 />
              {t("action.delete")}
            </Button>
          </>
        }
      />

      {detail.error ? <ErrorBlock error={detail.error} onRetry={detail.reload} /> : null}
      {detail.loading && !detail.data ? <LoadingBlock rows={4} /> : null}

      {monitor ? (
        <>
          <Card className="flex flex-wrap items-center justify-between gap-4 px-4 py-3">
            <div className="flex flex-wrap items-center gap-3">
              <StatusBadge status={status} />
              <KindTag kind={monitor.kind} />
              <span className="font-mono text-xs text-muted-foreground">{monitor.target}</span>
              {card ? (
                <span className="num text-xs text-muted-foreground">
                  {t("overview.uptime24h")}: {formatPercent(card.uptime24h, 2, locale)}
                </span>
              ) : null}
            </div>
            <div className="flex items-center gap-2">
              <span className="text-xs text-muted-foreground">{t("monitors.enabled")}</span>
              <Switch checked={monitor.enabled} disabled={busy} onCheckedChange={(checked) => void toggleEnabled(checked)} />
            </div>
          </Card>

          {card && card.states.length > 0 ? (
            <Card>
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
                  {card.states.map((state) => (
                    <TableRow key={`${state.monitorId}-${state.probeId}`}>
                      <TableCell className="font-mono text-xs">{state.probeId}</TableCell>
                      <TableCell>
                        <StatusBadge status={state.status === "down" ? "down" : state.status === "up" ? "up" : "pending"} />
                      </TableCell>
                      <TableCell className="num text-right text-xs">{formatLatency(state.lastLatencyMs)}</TableCell>
                      <TableCell className="num text-xs text-muted-foreground">{formatRelativeTime(state.lastCheckAt, Date.now(), locale)}</TableCell>
                      <TableCell className="max-w-80 truncate text-xs text-muted-foreground">{state.lastMessage ?? ""}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </Card>
          ) : null}

          <div className="flex flex-wrap items-center justify-between gap-2">
            <Tabs value={range} onValueChange={(value) => setRange(value as TimeRange)}>
              <TabsList>
                {RANGE_KEYS.map((key) => (
                  <TabsTrigger key={key} value={key}>
                    {t(`monitors.range.${key}`)}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
            <Select value={probeId} onValueChange={setProbeId}>
              <SelectTrigger className="w-48" aria-label={t("monitors.location")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL_LOCATIONS}>{t("monitors.allLocations")}</SelectItem>
                {probeOptions.map((option) => (
                  <SelectItem key={option} value={option}>
                    {option}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          {series.error ? <ErrorBlock error={series.error} onRetry={series.reload} /> : null}

          <Card>
            <CardHeader>
              <CardTitle>{t("monitors.uptime")}</CardTitle>
            </CardHeader>
            <CardContent>
              {buckets.length === 0 ? (
                <EmptyBlock className="border-0" message={t("monitors.noResults")} />
              ) : (
                <ChartContainer config={chartConfig} className="h-32">
                  <BarChart data={buckets} margin={{ top: 4, right: 4, bottom: 0, left: 0 }} barCategoryGap={1}>
                    <CartesianGrid vertical={false} strokeDasharray="2 2" />
                    <XAxis dataKey="start" tickFormatter={(value: string) => formatTime(value, locale)} minTickGap={32} tickLine={false} axisLine={false} />
                    <YAxis domain={[0, 1]} hide />
                    <ChartTooltip
                      content={
                        <ChartTooltipContent
                          labelFormatter={(label) => formatDateTime(String(label), locale)}
                          formatter={(value) => formatPercent(Number(value), 2, locale)}
                        />
                      }
                    />
                    <Bar dataKey="uptimeRatio" radius={1} isAnimationActive={false}>
                      {buckets.map((bucket) => (
                        <Cell key={bucket.start} fill={FILL[bucketStatus(bucket)]} />
                      ))}
                    </Bar>
                  </BarChart>
                </ChartContainer>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>{t("monitors.latency")}</CardTitle>
            </CardHeader>
            <CardContent>
              {buckets.length === 0 ? (
                <EmptyBlock className="border-0" message={t("monitors.noResults")} />
              ) : (
                <ChartContainer config={chartConfig} className="h-52">
                  <AreaChart data={buckets} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
                    <CartesianGrid vertical={false} strokeDasharray="2 2" />
                    <XAxis dataKey="start" tickFormatter={(value: string) => formatTime(value, locale)} minTickGap={32} tickLine={false} axisLine={false} />
                    <YAxis width={44} tickFormatter={(value: number) => String(Math.round(value))} tickLine={false} axisLine={false} />
                    <ChartTooltip
                      content={
                        <ChartTooltipContent
                          labelFormatter={(label) => formatDateTime(String(label), locale)}
                          formatter={(value) => formatLatency(Number(value))}
                        />
                      }
                    />
                    <Area
                      dataKey="avgLatencyMs"
                      type="monotone"
                      stroke="var(--color-avgLatencyMs)"
                      fill="var(--color-avgLatencyMs)"
                      fillOpacity={0.15}
                      strokeWidth={1.5}
                      connectNulls
                      isAnimationActive={false}
                    />
                  </AreaChart>
                </ChartContainer>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>{t("monitors.incidents")}</CardTitle>
            </CardHeader>
            {incidents.error ? (
              <CardContent>
                <ErrorBlock error={incidents.error} onRetry={incidents.reload} />
              </CardContent>
            ) : (incidents.data ?? []).length === 0 ? (
              <CardContent>
                <EmptyBlock className="border-0" message={t("monitors.noIncidents")} />
              </CardContent>
            ) : (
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
                  {(incidents.data ?? []).map((incident) => (
                    <TableRow key={incident.id}>
                      <TableCell className="num text-xs">{formatDateTime(incident.startedAt, locale)}</TableCell>
                      <TableCell className="num text-xs">
                        {incident.resolvedAt ? formatDateTime(incident.resolvedAt, locale) : t("overview.ongoing")}
                      </TableCell>
                      <TableCell className="num text-right text-xs">
                        {formatDuration(((incident.resolvedAt ? Date.parse(incident.resolvedAt) : Date.now()) - Date.parse(incident.startedAt)) / 1000, locale)}
                      </TableCell>
                      <TableCell className="font-mono text-xs">{incident.probeId}</TableCell>
                      <TableCell className="num text-right text-xs">{incident.consecutiveFailures}</TableCell>
                      <TableCell className="max-w-64 truncate text-xs text-muted-foreground">{incident.lastError ?? ""}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>{t("monitors.results")}</CardTitle>
            </CardHeader>
            {results.error ? (
              <CardContent>
                <ErrorBlock error={results.error} onRetry={results.reload} />
              </CardContent>
            ) : (results.data ?? []).length === 0 ? (
              <CardContent>
                <EmptyBlock className="border-0" message={t("monitors.noResults")} />
              </CardContent>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("monitors.checkedAt")}</TableHead>
                    <TableHead>{t("monitors.probe")}</TableHead>
                    <TableHead>{t("monitors.result")}</TableHead>
                    <TableHead className="text-right">{t("monitors.latency")}</TableHead>
                    <TableHead className="text-right">{t("monitors.statusCode")}</TableHead>
                    <TableHead>{t("monitors.message")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(results.data ?? []).map((result) => (
                    <TableRow key={result.id}>
                      <TableCell className="num text-xs">{formatDateTime(result.at, locale)}</TableCell>
                      <TableCell className="font-mono text-xs">{result.probeId}</TableCell>
                      <TableCell>
                        <span className="inline-flex items-center gap-1.5 text-xs">
                          <StatusIcon status={result.ok ? "up" : "down"} className="size-3" />
                          {result.ok ? t("monitors.ok") : t("monitors.failed")}
                        </span>
                      </TableCell>
                      <TableCell className="num text-right text-xs">{formatLatency(result.latencyMs)}</TableCell>
                      <TableCell className="num text-right text-xs">{result.statusCode ?? ""}</TableCell>
                      <TableCell className="max-w-64 truncate text-xs text-muted-foreground">{result.message ?? ""}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </Card>
        </>
      ) : null}

      {formOpen && monitor ? (
        <MonitorForm open={formOpen} onOpenChange={setFormOpen} monitor={monitor} onSaved={detail.reload} />
      ) : null}

      <AlertDialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("monitors.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{t("monitors.deleteConfirm", { name: monitor?.name ?? "" })}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={busy} onClick={() => void remove()}>
              {t("action.delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
