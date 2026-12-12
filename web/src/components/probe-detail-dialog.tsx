import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import { OutdatedChip, PresenceBadge, presenceOf } from "@/components/probe-presence";
import { RouteLink } from "@/components/route-link";
import { StatusBadge } from "@/components/status-badge";
import { EmptyBlock, ErrorBlock, LoadingBlock } from "@/components/states";
import { ChartContainer, ChartTooltip, type ChartConfig } from "@/components/ui/chart";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { formatDateTime, formatLatency, formatPercent, formatRelativeTime } from "@/lib/format";
import { useProbeDetailQuery, useProbeTrendQuery } from "@/lib/queries/probes";
import type { ProbeDetail, ProbeWindow } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";

const trendChartConfig: ChartConfig = {
  ok: { label: "status.up", color: "var(--up)" },
  down: { label: "status.down", color: "var(--down)" },
};

// Detail view for one probe, lazy-loaded by the probes page: it pulls the
// probe's detail and trend only when opened, keeping recharts and the
// per-probe payloads out of the list page's initial render.

export function ProbeDetailDialog({
  probeID,
  probeName,
  window,
  onClose,
}: {
  probeID: string;
  probeName?: string;
  window: ProbeWindow;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const detail = useProbeDetailQuery(probeID, window);

  const renderBody = (data: ProbeDetail) => (
    <div className="space-y-4">
      <dl className="grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-3">
        <DetailField label={t("probes.status")}>
          <PresenceBadge presence={presenceOf(data, Date.now())} />
        </DetailField>
        <DetailField label={t("probes.location")}>{data.location}</DetailField>
        <DetailField label={t("plugins.version")}>
          <span className="num font-mono text-xs">{data.version ?? "—"}</span>{" "}
          <span className="text-xs text-muted-foreground">
            ({t("probes.protocol")} {data.protocolVersion})
          </span>
          {data.outdated ? (
            <span className="ml-1.5 align-middle">
              <OutdatedChip />
            </span>
          ) : null}
        </DetailField>
        <DetailField label={t("probes.lastSeen")}>
          {data.lastSeenAt ? formatRelativeTime(data.lastSeenAt, Date.now(), locale) : t("settings.never")}
        </DetailField>
        <DetailField label={t("probes.createdAt")}>
          {data.createdAt ? formatDateTime(data.createdAt, locale) : "—"}
        </DetailField>
        <DetailField label={t("probes.assignedMonitors")}>
          <span className="num">
            {data.assignedMonitors} ({data.upMonitors} {t("status.up")} · {data.downMonitors} {t("status.down")})
          </span>
        </DetailField>
        <DetailField label={t("probes.successRate")}>
          <span className="num">
            {formatPercent(data.successRate, 1, locale)}
            {data.successRate !== undefined ? (
              <span className="text-xs text-muted-foreground">
                {" "}
                ({data.ok}/{data.checks} {t("probes.checks")})
              </span>
            ) : null}
          </span>
        </DetailField>
        <DetailField label={t("probes.avgLatency")}>
          <span className="num">{formatLatency(data.avgLatencyMs)}</span>
        </DetailField>
        <DetailField label={t("probes.lastResult")}>
          {data.lastResultAt ? formatRelativeTime(data.lastResultAt, Date.now(), locale) : t("settings.never")}
        </DetailField>
      </dl>

      <ProbeTrendChart probeID={data.id} />

      <div>
        <h3 className="mb-2 text-sm font-medium">{t("probes.monitors")}</h3>
        {data.monitors.length === 0 ? (
          <EmptyBlock message={t("probes.noMonitors")} />
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("probes.monitor")}</TableHead>
                <TableHead>{t("probes.status")}</TableHead>
                <TableHead className="hidden sm:table-cell">{t("probes.lastCheck")}</TableHead>
                <TableHead className="hidden sm:table-cell">{t("probes.latency")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.monitors.map((monitor) => (
                <TableRow key={monitor.monitorId}>
                  <TableCell>
                    <RouteLink
                      route={{ name: "monitor", id: monitor.monitorId }}
                      className="font-medium hover:underline"
                    >
                      {monitor.name}
                    </RouteLink>
                    {monitor.status === "down" && monitor.downSince ? (
                      <span className="block text-[11px] text-down">
                        {t("probes.downSince")} {formatRelativeTime(monitor.downSince, Date.now(), locale)}
                      </span>
                    ) : null}
                    {monitor.lastMessage ? (
                      <span
                        className="block max-w-64 truncate text-[11px] text-muted-foreground"
                        title={monitor.lastMessage}
                      >
                        {monitor.lastMessage}
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell>
                    <StatusBadge status={monitor.status} />
                  </TableCell>
                  <TableCell className="num hidden text-xs text-muted-foreground sm:table-cell">
                    {monitor.lastCheckAt
                      ? formatRelativeTime(monitor.lastCheckAt, Date.now(), locale)
                      : t("settings.never")}
                  </TableCell>
                  <TableCell className="num hidden text-xs sm:table-cell">
                    {formatLatency(monitor.lastLatencyMs)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>
    </div>
  );

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto [overscroll-behavior:contain] sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{detail.data?.name ?? probeName ?? t("probes.title")}</DialogTitle>
          <DialogDescription>{detail.data?.location ?? probeName ?? t("probes.title")}</DialogDescription>
        </DialogHeader>
        {detail.isPending ? <LoadingBlock rows={3} /> : null}
        {detail.error ? <ErrorBlock error={detail.error} onRetry={() => void detail.refetch()} /> : null}
        {detail.data ? renderBody(detail.data) : null}
      </DialogContent>
    </Dialog>
  );
}

type TrendChartPoint = {
  label: string;
  start: string;
  ok: number;
  down: number;
  total: number;
  avgLatencyMs?: number;
};

function TrendTooltip({
  active,
  payload,
}: {
  active?: boolean;
  payload?: ReadonlyArray<{ payload?: TrendChartPoint }>;
}) {
  const { t, locale } = useI18n();
  const point = payload?.[0]?.payload;
  if (!active || !point) return null;
  return (
    <div className="min-w-44 rounded-lg bg-popover p-3 text-xs shadow-md ring-1 ring-foreground/10">
      <p className="text-muted-foreground">{formatDateTime(point.start, locale)}</p>
      <p className="mt-1.5 flex items-center gap-1.5">
        <span className="size-2 rounded-full" style={{ backgroundColor: "var(--up)" }} />
        {t("status.up")} <span className="num">{point.ok}</span>
      </p>
      <p className="mt-0.5 flex items-center gap-1.5">
        <span className="size-2 rounded-full" style={{ backgroundColor: "var(--down)" }} />
        {t("status.down")} <span className="num">{point.down}</span>
      </p>
      {point.avgLatencyMs !== undefined ? (
        <p className="num mt-1.5 text-muted-foreground">
          {t("probes.avgLatency")} {formatLatency(point.avgLatencyMs)}
        </p>
      ) : null}
    </div>
  );
}

// Hourly check volume for the last 24 hours, stacked ok/down. Fixed at 24h
// regardless of the list window: the question it answers (when did quality
// change?) is a day-scale one, and longer windows use day buckets that
// flatten exactly that signal.
function ProbeTrendChart({ probeID }: { probeID: string }) {
  const { t, locale } = useI18n();
  const trend = useProbeTrendQuery(probeID, "24h");

  const points: TrendChartPoint[] = (trend.data?.points ?? []).map((point) => ({
    label: new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" }).format(new Date(point.start)),
    start: point.start,
    ok: point.ok,
    down: point.total - point.ok,
    total: point.total,
    avgLatencyMs: point.avgLatencyMs,
  }));
  const totalChecks = points.reduce((sum, point) => sum + point.total, 0);

  return (
    <div>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium">{t("probes.trend24h")}</h3>
        <p className="flex items-center gap-x-3 text-xs text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-full" style={{ backgroundColor: "var(--up)" }} />
            {t("status.up")}
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-full" style={{ backgroundColor: "var(--down)" }} />
            {t("status.down")}
          </span>
        </p>
      </div>
      {trend.error ? <ErrorBlock error={trend.error} onRetry={() => void trend.refetch()} /> : null}
      {trend.isPending ? <LoadingBlock rows={2} /> : null}
      {!trend.isPending && totalChecks === 0 ? <EmptyBlock message={t("monitors.noResults")} /> : null}
      {totalChecks > 0 ? (
        <ChartContainer config={trendChartConfig} className="aspect-auto h-[180px] w-full">
          <BarChart data={points} margin={{ left: 4, right: 4 }}>
            <CartesianGrid vertical={false} />
            <XAxis
              dataKey="label"
              tickLine={false}
              axisLine={false}
              tickMargin={8}
              minTickGap={24}
              tick={{ fontSize: 11 }}
            />
            <YAxis width={32} allowDecimals={false} tickLine={false} axisLine={false} tick={{ fontSize: 11 }} />
            <ChartTooltip cursor={false} content={<TrendTooltip />} />
            <Bar dataKey="ok" stackId="checks" fill="var(--color-ok)" isAnimationActive={false} />
            <Bar
              dataKey="down"
              stackId="checks"
              fill="var(--color-down)"
              radius={[3, 3, 0, 0]}
              isAnimationActive={false}
            />
          </BarChart>
        </ChartContainer>
      ) : null}
    </div>
  );
}

function DetailField({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 truncate">{children}</dd>
    </div>
  );
}
