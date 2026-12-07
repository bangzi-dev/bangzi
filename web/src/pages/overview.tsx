import { RefreshCw } from "lucide-react";
import { useMemo } from "react";
import { KindTag } from "@/components/kind-tag";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader } from "@/components/states";
import { StatusBadge, StatusIcon, StatusMeter } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { api } from "@/lib/api";
import { formatDuration, formatLatency, formatPercent, formatRelativeTime } from "@/lib/format";
import { routeHref } from "@/lib/router";
import { aggregateStatus, isOngoing, statusRank, type Status } from "@/lib/status";
import type { Incident, MonitorCard } from "@/lib/types";
import { useAsync } from "@/lib/use-async";
import { useI18n } from "@/lib/use-i18n";
import { cn } from "@/lib/utils";

const POLL_MS = 15000;

const LEFT_EDGE: Record<Status, string> = {
  up: "border-l-up",
  down: "border-l-down",
  degraded: "border-l-degraded",
  pending: "border-l-pending",
};

function SummaryCell({ label, value, icon }: { label: string; value: string; icon?: Status }) {
  return (
    <div className="flex flex-col gap-1 px-4 py-3">
      <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
        {icon ? <StatusIcon status={icon} className="size-3" /> : null}
        {label}
      </span>
      <span className="num text-xl font-semibold tracking-tight">{value}</span>
    </div>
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
    <Card className={cn("border-l-2 p-3", LEFT_EDGE[status])}>
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <a
            href={routeHref({ name: "monitor", id: card.id })}
            className="block truncate font-medium hover:underline"
          >
            {card.name}
          </a>
          <p className="truncate font-mono text-xs text-muted-foreground">{card.target}</p>
        </div>
        <StatusBadge status={status} />
      </div>

      <div className="mt-3 flex items-center gap-3">
        <div className="flex-1">
          <StatusMeter ratio={card.uptime24h} status={status} />
        </div>
        <span className="num text-xs font-medium">{formatPercent(card.uptime24h, 2, locale)}</span>
      </div>

      <div className="mt-2 flex items-center justify-between gap-2 text-xs text-muted-foreground">
        <span className="flex items-center gap-1.5">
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
        <p className="mt-1 text-xs text-muted-foreground">
          {t("overview.lastCheck")}: <span className="num">{formatRelativeTime(lastCheck, Date.now(), locale)}</span>
        </p>
      ) : null}
    </Card>
  );
}

function IncidentList({ incidents, monitors }: { incidents: Incident[]; monitors: MonitorCard[] }) {
  const { t, locale } = useI18n();
  const names = new Map(monitors.map((monitor) => [monitor.id, monitor.name]));
  if (incidents.length === 0) return <EmptyBlock message={t("overview.noIncidents")} />;
  return (
    <ul className="divide-y divide-border">
      {incidents.map((incident) => (
        <li key={incident.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5">
          <div className="min-w-0">
            <a
              href={routeHref({ name: "monitor", id: incident.monitorId })}
              className="font-medium hover:underline"
            >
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
  const { t, locale } = useI18n();
  const { data, error, loading, reload } = useAsync(() => api.dashboard(), [], { pollMs: POLL_MS });

  const tiles = useMemo(() => {
    return (data?.monitors ?? [])
      .map((card) => ({ card, status: aggregateStatus(card.states, card.uptime24h) }))
      .sort((a, b) => statusRank(a.status) - statusRank(b.status) || a.card.name.localeCompare(b.card.name));
  }, [data]);

  const counts = useMemo(() => {
    const initial: Record<Status, number> = { up: 0, down: 0, degraded: 0, pending: 0 };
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
        actions={
          <Button variant="outline" size="sm" onClick={reload}>
            <RefreshCw />
            {t("action.refresh")}
          </Button>
        }
      />

      {error ? <ErrorBlock error={error} onRetry={reload} /> : null}
      {loading && !data ? <LoadingBlock rows={4} /> : null}

      {data ? (
        <>
          <Card className="grid grid-cols-2 divide-x divide-y divide-border sm:grid-cols-3 lg:grid-cols-6">
            <SummaryCell label={t("status.up")} value={String(counts.up)} icon="up" />
            <SummaryCell label={t("status.down")} value={String(counts.down)} icon="down" />
            <SummaryCell label={t("status.degraded")} value={String(counts.degraded)} icon="degraded" />
            <SummaryCell label={t("status.pending")} value={String(counts.pending)} icon="pending" />
            <SummaryCell label={t("overview.uptime24h")} value={formatPercent(meanUptime, 2, locale)} />
            <SummaryCell label={t("overview.openIncidents")} value={String(openIncidents.length)} />
          </Card>

          <section className="space-y-2">
            <h2 className="text-sm font-semibold">{t("overview.incidents")}</h2>
            <Card>
              <IncidentList incidents={openIncidents} monitors={data.monitors} />
            </Card>
          </section>

          <section className="space-y-2">
            <h2 className="text-sm font-semibold">{t("overview.monitors")}</h2>
            {tiles.length === 0 ? (
              <EmptyBlock message={t("overview.noMonitors")} />
            ) : (
              <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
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
