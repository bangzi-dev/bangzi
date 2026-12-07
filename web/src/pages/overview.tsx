import { ArrowRight } from "lucide-react";
import { useMemo } from "react";
import { Chip } from "@/components/chip";
import { KindTag } from "@/components/kind-tag";
import { Panel } from "@/components/panel";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { StatusBadge, StatusIcon, StatusMeter } from "@/components/status-badge";
import { api } from "@/lib/api";
import { formatDuration, formatLatency, formatPercent, formatRelativeTime } from "@/lib/format";
import { routeHref } from "@/lib/router";
import { aggregateStatus, isOngoing, statusRank, type Status } from "@/lib/status";
import type { TranslationKey } from "@/lib/i18n";
import type { Incident, MonitorCard } from "@/lib/types";
import { useAsync } from "@/lib/use-async";
import { useI18n } from "@/lib/use-i18n";
import { cn } from "@/lib/utils";

const POLL_MS = 15000;
const BAR_ORDER: Status[] = ["up", "degraded", "pending", "down"];
const BAR_FILL: Record<Status, string> = {
  up: "bg-up",
  degraded: "bg-degraded",
  pending: "bg-pending",
  down: "bg-down",
};

type Counts = Record<Status, number>;

type HeadlineKey = "overview.hero.operational" | "overview.hero.pending" | "overview.hero.down" | "overview.hero.degraded";

function headlineFor(counts: Counts, total: number): { status: Status; key: HeadlineKey; count?: number } {
  if (counts.down > 0) return { status: "down", key: "overview.hero.down", count: counts.down };
  if (counts.degraded > 0) return { status: "degraded", key: "overview.hero.degraded", count: counts.degraded };
  if (total > 0 && counts.pending === total) return { status: "pending", key: "overview.hero.pending" };
  return { status: "up", key: "overview.hero.operational" };
}

// The whole fleet in one line: proportion of monitors per status, so a single
// glance answers "is anything wrong" before any number is read.
function StatusBar({ counts, total, label }: { counts: Counts; total: number; label: string }) {
  if (total === 0) return <div className="h-2 rounded-full bg-muted" />;
  return (
    <div className="flex h-2 gap-0.5 overflow-hidden rounded-full bg-muted" role="img" aria-label={label}>
      {BAR_ORDER.map((status) =>
        counts[status] > 0 ? (
          <div key={status} className={cn("h-full first:rounded-l-full last:rounded-r-full", BAR_FILL[status])} style={{ width: `${(counts[status] / total) * 100}%` }} />
        ) : null,
      )}
    </div>
  );
}

function FleetHero({
  counts,
  total,
  meanUptime,
  openIncidents,
}: {
  counts: Counts;
  total: number;
  meanUptime?: number;
  openIncidents: number;
}) {
  const { t, locale } = useI18n();
  const headline = headlineFor(counts, total);
  const alert = headline.status === "down" || headline.status === "degraded";
  const headlineText =
    headline.count === undefined
      ? t(headline.key as TranslationKey)
      : t(`${headline.key}.${headline.count === 1 ? "one" : "other"}` as TranslationKey, { count: headline.count });

  const stats: Array<{ status: Status; label: string; value: number }> = [
    { status: "up", label: t("status.up"), value: counts.up },
    { status: "degraded", label: t("status.degraded"), value: counts.degraded },
    { status: "down", label: t("status.down"), value: counts.down },
    { status: "pending", label: t("status.pending"), value: counts.pending },
  ];

  return (
    <Panel className="relative overflow-hidden p-6">
      <div aria-hidden className="pointer-events-none absolute -top-32 -right-24 size-96 rounded-full bg-brand-soft/60 blur-3xl dark:bg-brand-soft/40" />
      <div className="relative flex flex-wrap items-end justify-between gap-x-10 gap-y-6">
        <div className="space-y-2">
          <p className="flex items-center gap-2 text-sm font-medium">
            <span className="relative flex size-4 items-center justify-center">
              {alert ? (
                <span
                  className={cn("absolute inset-0 rounded-full opacity-30 animate-ping", headline.status === "down" ? "bg-down" : "bg-degraded")}
                />
              ) : null}
              <StatusIcon status={headline.status} />
            </span>
            {headlineText}
          </p>
          <p className="num text-4xl font-semibold tracking-tight">{formatPercent(meanUptime, 2, locale)}</p>
          <p className="text-xs text-muted-foreground">
            {t("overview.uptime24h")} · {t(total === 1 ? "overview.monitorCount.one" : "overview.monitorCount.other", { count: total })}
          </p>
        </div>

        <dl className="flex flex-wrap items-end gap-x-8 gap-y-4">
          {stats.map((stat) => (
            <div key={stat.status} className="space-y-1">
              <dt className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <StatusIcon status={stat.status} className="size-3" />
                {stat.label}
              </dt>
              <dd className="num text-xl font-medium">{stat.value}</dd>
            </div>
          ))}
          <div className="space-y-1">
            <dt className="text-xs text-muted-foreground">{t("overview.openIncidents")}</dt>
            <dd className="num text-xl font-medium">{openIncidents}</dd>
          </div>
        </dl>
      </div>

      <StatusBar counts={counts} total={total} label={t("overview.byStatus")} />
    </Panel>
  );
}

function MonitorTile({ card, status }: { card: MonitorCard; status: Status }) {
  const { t, locale } = useI18n();
  const lastCheck = card.states
    .map((state) => state.lastCheckAt)
    .filter((value): value is string => Boolean(value))
    .sort()
    .at(-1);

  return (
    <Panel className="group relative gap-4 p-5 transition-colors hover:ring-border">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <a
            href={routeHref({ name: "monitor", id: card.id })}
            className="block truncate font-medium after:absolute after:inset-0 after:rounded-2xl focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-ring group-hover:underline"
          >
            {card.name}
          </a>
          <p className="truncate font-mono text-xs text-muted-foreground">{card.target}</p>
        </div>
        <StatusBadge status={status} />
      </div>

      <div className="flex items-center gap-3">
        <div className="flex-1">
          <StatusMeter ratio={card.uptime24h} status={status} />
        </div>
        <span className="num text-xs font-medium">{formatPercent(card.uptime24h, 2, locale)}</span>
      </div>

      <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
        <span className="flex items-center gap-2">
          <KindTag kind={card.kind} />
          {card.states.length > 0
            ? t(card.states.length === 1 ? "overview.locationCount.one" : "overview.locationCount.other", {
                count: card.states.length,
              })
            : null}
        </span>
        <span className="num">{formatLatency(card.avgLatency24h)}</span>
      </div>

      {lastCheck ? (
        <p className="text-xs text-muted-foreground">
          {t("overview.lastCheck")}: <span className="num">{formatRelativeTime(lastCheck, Date.now(), locale)}</span>
        </p>
      ) : null}
    </Panel>
  );
}

function IncidentList({ incidents, monitors }: { incidents: Incident[]; monitors: MonitorCard[] }) {
  const { t, locale } = useI18n();
  const names = new Map(monitors.map((monitor) => [monitor.id, monitor.name]));
  if (incidents.length === 0) return <EmptyBlock className="border-0" message={t("overview.noIncidents")} />;
  return (
    <ul className="divide-y divide-border/60">
      {incidents.map((incident) => (
        <li key={incident.id} className="flex flex-wrap items-center justify-between gap-2 px-5 py-3">
          <div className="min-w-0">
            <a href={routeHref({ name: "monitor", id: incident.monitorId })} className="font-medium hover:underline">
              {names.get(incident.monitorId) ?? `#${incident.monitorId}`}
            </a>
            <p className="truncate text-xs text-muted-foreground">
              <span className="font-mono">{incident.probeId}</span>
              {incident.lastError ? ` · ${incident.lastError}` : ""}
            </p>
          </div>
          <div className="flex items-center gap-3 text-xs">
            <span className="num text-muted-foreground">{formatRelativeTime(incident.startedAt, Date.now(), locale)}</span>
            <span className="num font-medium">
              {formatDuration(((incident.resolvedAt ? Date.parse(incident.resolvedAt) : Date.now()) - Date.parse(incident.startedAt)) / 1000, locale)}
            </span>
            <StatusBadge status="down" />
          </div>
        </li>
      ))}
    </ul>
  );
}

export function OverviewPage() {
  const { t } = useI18n();
  const { data, error, loading, reloading, reload } = useAsync(() => api.dashboard(), [], { pollMs: POLL_MS });

  const tiles = useMemo(() => {
    return (data?.monitors ?? [])
      .map((card) => ({ card, status: aggregateStatus(card.states, card.uptime24h) }))
      .sort((a, b) => statusRank(a.status) - statusRank(b.status) || a.card.name.localeCompare(b.card.name));
  }, [data]);

  const counts = useMemo(() => {
    const initial: Counts = { up: 0, down: 0, degraded: 0, pending: 0 };
    for (const tile of tiles) initial[tile.status] += 1;
    return initial;
  }, [tiles]);

  const openIncidents = (data?.incidents ?? []).filter(isOngoing);
  const meanUptime = tiles.length > 0 ? tiles.reduce((sum, tile) => sum + tile.card.uptime24h, 0) / tiles.length : undefined;

  return (
    <>
      <PageHeader
        title={t("overview.title")}
        description={t("overview.subtitle")}
        actions={<RefreshButton onRefresh={reload} busy={reloading} />}
      />

      {error ? <ErrorBlock error={error} onRetry={reload} /> : null}
      {loading && !data ? <LoadingBlock rows={4} /> : null}

      {data ? (
        <>
          <FleetHero counts={counts} total={tiles.length} meanUptime={meanUptime} openIncidents={openIncidents.length} />

          <section className="space-y-3">
            <h2 className="flex items-center gap-2 text-sm font-semibold">
              {t("overview.incidents")}
              <Chip className="num">{openIncidents.length}</Chip>
            </h2>
            <Panel className="py-0">
              <IncidentList incidents={openIncidents} monitors={data.monitors} />
            </Panel>
          </section>

          <section className="space-y-3">
            <div className="flex items-center justify-between gap-3">
              <h2 className="flex items-center gap-2 text-sm font-semibold">
                {t("overview.monitors")}
                <Chip className="num">{tiles.length}</Chip>
              </h2>
              <a
                href={routeHref({ name: "monitors" })}
                className="inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
              >
                {t("overview.viewAll")}
                <ArrowRight className="size-3" />
              </a>
            </div>
            {tiles.length === 0 ? (
              <EmptyBlock message={t("overview.noMonitors")} />
            ) : (
              <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
                {tiles.map((tile) => (
                  <MonitorTile key={tile.card.id} card={tile.card} status={tile.status} />
                ))}
              </div>
            )}
          </section>
        </>
      ) : null}
    </>
  );
}
