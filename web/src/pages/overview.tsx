import { ArrowRight } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Chip } from "@/components/chip";
import { ActiveFilterBar, type ActiveFilter } from "@/components/filter-bar";
import { SearchInput, useSearchShortcut } from "@/components/search-input";
import { MonitorSortSelect } from "@/components/monitor-sort-select";
import { Button } from "@/components/ui/button";
import { Panel } from "@/components/panel";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { StatusDot, StatusMeter } from "@/components/status-badge";
import {
  EMPTY,
  formatDuration,
  formatInterval,
  formatLatency,
  formatPercent,
  formatRelativeTime,
  formatUptimeDuration,
} from "@/lib/format";
import { RouteLink } from "@/components/route-link";
import { aggregateStatus, compareMonitors, isOngoing, statusRank, type MonitorSort, type Status } from "@/lib/status";
import type { TranslationKey } from "@/lib/i18n";
import type { Incident, MonitorCard } from "@/lib/types";
import { useDashboardQuery } from "@/lib/queries/dashboard";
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
const ATTENTION: Status[] = ["down", "degraded", "pending"];

type Counts = Record<Status, number>;
type Filter = Status | "paused" | null;

type HeadlineKey =
  "overview.hero.operational" | "overview.hero.pending" | "overview.hero.down" | "overview.hero.degraded";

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
          <div
            key={status}
            className={cn("h-full first:rounded-l-full last:rounded-r-full", BAR_FILL[status])}
            style={{ width: `${(counts[status] / total) * 100}%` }}
          />
        ) : null,
      )}
    </div>
  );
}

function StatCard({
  label,
  value,
  status,
  active,
  onClick,
}: {
  label: string;
  value: number;
  status?: Status;
  active?: boolean;
  onClick?: () => void;
}) {
  return (
    <Panel
      className={cn(
        "relative gap-1.5 p-3.5 transition-[transform,box-shadow] sm:gap-2 sm:p-5",
        onClick && "cursor-pointer motion-safe:hover:-translate-y-0.5 hover:ring-brand/40",
        active && "bg-brand-soft ring-brand",
      )}
    >
      <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
        {status ? <StatusDot status={status} className="size-4" /> : null}
        {label}
      </span>
      <span className="stat-num text-xl font-semibold sm:text-2xl">{value}</span>
      {onClick ? (
        <button
          type="button"
          aria-pressed={active}
          aria-label={label}
          onClick={onClick}
          className="absolute inset-0 rounded-2xl focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        />
      ) : null}
    </Panel>
  );
}

function StatusSummary({
  counts,
  paused,
  total,
  checkedTotal,
  meanUptime,
  openIncidents,
  filter,
  onFilter,
}: {
  counts: Counts;
  paused: number;
  total: number;
  checkedTotal: number;
  meanUptime?: number;
  openIncidents: number;
  filter: Filter;
  onFilter: (filter: Filter) => void;
}) {
  const { t, locale } = useI18n();
  const headline = headlineFor(counts, checkedTotal);
  const alert = headline.status === "down" || headline.status === "degraded";
  const headlineText =
    headline.count === undefined
      ? t(headline.key as TranslationKey)
      : t(headline.key as TranslationKey, { count: headline.count });

  const toggle = (next: Filter) => onFilter(filter === next ? null : next);

  return (
    <section className="space-y-4">
      <div className="space-y-1">
        <p className="flex items-center gap-2.5 text-sm font-medium">
          <span className="relative flex items-center justify-center">
            {alert ? (
              <span
                className={cn(
                  "absolute inset-0 rounded-full opacity-30 animate-ping motion-reduce:animate-none",
                  headline.status === "down" ? "bg-down" : "bg-degraded",
                )}
              />
            ) : null}
            <StatusDot status={headline.status} />
          </span>
          {headlineText}
        </p>
        <p className="text-xs text-muted-foreground">
          {t("overview.uptime24h")} <span className="num">{formatPercent(meanUptime, 2, locale)}</span> ·{" "}
          {t("overview.monitorCount", { count: total })}
        </p>
      </div>

      <div className="grid grid-cols-3 gap-2.5 sm:gap-4 lg:grid-cols-6">
        <StatCard
          label={t("status.up")}
          value={counts.up}
          status="up"
          active={filter === "up"}
          onClick={() => toggle("up")}
        />
        <StatCard
          label={t("status.degraded")}
          value={counts.degraded}
          status="degraded"
          active={filter === "degraded"}
          onClick={() => toggle("degraded")}
        />
        <StatCard
          label={t("status.down")}
          value={counts.down}
          status="down"
          active={filter === "down"}
          onClick={() => toggle("down")}
        />
        <StatCard
          label={t("status.pending")}
          value={counts.pending}
          status="pending"
          active={filter === "pending"}
          onClick={() => toggle("pending")}
        />
        <StatCard
          label={t("monitors.paused")}
          value={paused}
          status="pending"
          active={filter === "paused"}
          onClick={() => toggle("paused")}
        />
        <StatCard
          label={t("overview.openIncidents")}
          value={openIncidents}
          onClick={() =>
            document.getElementById("overview-incidents")?.scrollIntoView({ behavior: "smooth", block: "start" })
          }
        />
      </div>

      <StatusBar counts={counts} total={total} label={t("overview.byStatus")} />
    </section>
  );
}

// Shared shell for the overview list rows: status dot, a stretched-link
// title (the whole row is the link target) and trailing columns. Each row
// supplies its own subtitle line and trailing cells.
function RowShell({
  status,
  paused,
  monitorId,
  title,
  subtitle,
  children,
}: {
  status: Status;
  paused?: boolean;
  monitorId: number;
  title: string;
  subtitle: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className="relative flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/40">
      <StatusDot status={status} paused={paused} />
      <div className="min-w-0 flex-1">
        <RouteLink
          route={{ name: "monitor", id: monitorId }}
          className="block truncate font-medium after:absolute after:inset-0 hover:underline"
        >
          {title}
        </RouteLink>
        {subtitle}
      </div>
      {children}
    </div>
  );
}

function AttentionRow({ card, status, downForSec }: { card: MonitorCard; status: Status; downForSec?: number }) {
  const { t, locale } = useI18n();
  const paused = !card.enabled;
  const statusLabel = paused ? t("monitors.paused") : t(`status.${status}`);
  return (
    <RowShell
      status={status}
      paused={paused}
      monitorId={card.id}
      title={card.name}
      subtitle={
        <p className="truncate text-xs text-muted-foreground">
          <span className={cn(paused && "text-degraded")}>{statusLabel}</span>
          {downForSec === undefined ? null : <span className="num"> · {formatUptimeDuration(downForSec)}</span>}
        </p>
      }
    >
      <span className="num hidden text-xs text-muted-foreground sm:inline">
        {card.states.length === 0 ? EMPTY : formatPercent(card.uptime24h, 2, locale)}
      </span>
      <span className="num hidden items-center gap-1.5 text-xs text-muted-foreground sm:inline-flex">
        {formatInterval(card.intervalSec)}
      </span>
    </RowShell>
  );
}

function MonitorRow({ card, status, now }: { card: MonitorCard; status: Status; now: number }) {
  const { t, locale } = useI18n();
  const paused = !card.enabled;
  const lastCheck = card.states
    .map((state) => state.lastCheckAt)
    .filter((value): value is string => Boolean(value))
    .sort()
    .at(-1);

  return (
    <RowShell
      status={status}
      paused={paused}
      monitorId={card.id}
      title={card.name}
      subtitle={<p className="truncate font-mono text-xs text-muted-foreground">{card.target}</p>}
    >
      <div className="hidden w-24 shrink-0 sm:block">
        <StatusMeter ratio={card.uptime24h} status={status} />
      </div>
      <span className="num w-16 shrink-0 text-right text-xs">
        <span className="sr-only">{t("overview.colUptime")}: </span>
        {card.states.length === 0 ? EMPTY : formatPercent(card.uptime24h, 2, locale)}
      </span>
      <span className="num hidden w-20 shrink-0 text-right text-xs text-muted-foreground md:inline">
        <span className="sr-only">{t("overview.colLatency")}: </span>
        {formatLatency(card.avgLatency24h)}
      </span>
      <span className="num hidden w-24 shrink-0 text-right text-xs text-muted-foreground lg:inline">
        <span className="sr-only">{t("overview.colLastCheck")}: </span>
        {formatRelativeTime(lastCheck, now, locale)}
      </span>
    </RowShell>
  );
}

function IncidentRow({ incident, name, now }: { incident: Incident; name: string; now: number }) {
  const { t, locale } = useI18n();
  const ongoing = isOngoing(incident);
  const endedAt = incident.resolvedAt ? Date.parse(incident.resolvedAt) : now;
  return (
    <RowShell
      status={ongoing ? "down" : "up"}
      monitorId={incident.monitorId}
      title={name}
      subtitle={
        <p className="truncate text-xs text-muted-foreground" title={incident.lastError ?? undefined}>
          <span className="font-mono">{incident.probeId}</span>
          {ongoing ? (incident.lastError ? ` · ${incident.lastError}` : "") : ` · ${t("overview.recovered")}`}
        </p>
      }
    >
      <span className="num hidden text-xs text-muted-foreground sm:inline">
        {formatRelativeTime(incident.startedAt, now, locale)}
      </span>
      <span className="num w-20 text-right text-xs font-medium">
        {formatDuration((endedAt - Date.parse(incident.startedAt)) / 1000, locale)}
      </span>
    </RowShell>
  );
}

function SectionHeader({ title, count, children }: { title: string; count: number; children?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h2 className="flex items-center gap-2 text-sm font-semibold">
        {title}
        <Chip className="num">{count}</Chip>
      </h2>
      {children}
    </div>
  );
}

function MonitorsSection({
  tiles,
  filter,
  onFilterChange,
  now,
}: {
  tiles: { card: MonitorCard; status: Status }[];
  filter: Filter;
  onFilterChange: (filter: Filter) => void;
  now: number;
}) {
  const { t } = useI18n();
  const [sort, setSort] = useState<MonitorSort>("status");
  const [search, setSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  useSearchShortcut(searchRef);

  const visibleTiles = useMemo(() => {
    const needle = search.trim().toLowerCase();
    const filtered = (
      filter === null
        ? tiles
        : filter === "paused"
          ? tiles.filter((tile) => !tile.card.enabled)
          : tiles.filter((tile) => tile.status === filter)
    ).filter(
      (tile) =>
        needle === "" ||
        `${tile.card.name} ${tile.card.target} ${(tile.card.tags ?? []).join(" ")}`.toLowerCase().includes(needle),
    );
    if (sort === "status") return filtered;
    return [...filtered].sort((a, b) =>
      compareMonitors(
        sort,
        { name: a.card.name, uptime24h: a.card.uptime24h, avgLatency24h: a.card.avgLatency24h, status: a.status },
        { name: b.card.name, uptime24h: b.card.uptime24h, avgLatency24h: b.card.avgLatency24h, status: b.status },
      ),
    );
  }, [tiles, filter, sort, search]);

  const activeFilters: ActiveFilter[] = [
    ...(filter === null
      ? []
      : [
          {
            key: "status",
            label:
              filter === "paused"
                ? t("monitors.paused")
                : `${t("filter.status")}: ${t(`status.${filter}` as TranslationKey)}`,
            onRemove: () => onFilterChange(null),
          },
        ]),
    ...(search.trim() === ""
      ? []
      : [{ key: "search", label: `${t("filter.search")}: ${search.trim()}`, onRemove: () => setSearch("") }]),
  ];
  const clearFilters = () => {
    onFilterChange(null);
    setSearch("");
  };

  return (
    <section className="space-y-3">
      <SectionHeader title={t("overview.monitors")} count={visibleTiles.length}>
        <div className="flex flex-wrap items-center gap-3">
          <SearchInput
            value={search}
            onChange={setSearch}
            placeholder={t("monitors.searchPlaceholder")}
            inputRef={searchRef}
            className="w-52"
          />
          <MonitorSortSelect value={sort} onChange={setSort} />
          <RouteLink
            route={{ name: "monitors" }}
            className="inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
          >
            {t("overview.viewAll")}
            <ArrowRight className="size-3" />
          </RouteLink>
        </div>
      </SectionHeader>
      <ActiveFilterBar filters={activeFilters} onClearAll={clearFilters} />
      {visibleTiles.length === 0 ? (
        <EmptyBlock
          message={rowsEmpty(tiles.length, filter, t)}
          action={
            tiles.length === 0 ? (
              <Button size="sm" render={<RouteLink route={{ name: "monitors" }} />}>
                {t("monitors.new")}
              </Button>
            ) : (
              <Button size="sm" variant="outline" onClick={clearFilters}>
                {t("filter.clearAll")}
              </Button>
            )
          }
        />
      ) : (
        <Panel className="divide-y divide-border/60 gap-0 py-0">
          <div className="flex items-center gap-3 px-4 py-2 text-[11px] font-medium text-muted-foreground" aria-hidden>
            <span className="w-7 shrink-0" />
            <span className="min-w-0 flex-1">
              {t("monitors.name")} · {t("overview.colTarget")}
            </span>
            <span className="hidden w-24 shrink-0 sm:block">{t("overview.uptime24h")}</span>
            <span className="num w-16 shrink-0 text-right">{t("overview.colUptime")}</span>
            <span className="num hidden w-20 shrink-0 text-right md:inline">{t("overview.colLatency")}</span>
            <span className="num hidden w-24 shrink-0 text-right lg:inline">{t("overview.colLastCheck")}</span>
          </div>
          {visibleTiles.map((tile) => (
            <MonitorRow key={tile.card.id} card={tile.card} status={tile.status} now={now} />
          ))}
        </Panel>
      )}
    </section>
  );
}

function AttentionSection({
  tiles,
  downSince,
  now,
}: {
  tiles: { card: MonitorCard; status: Status }[];
  downSince: Map<number, string>;
  now: number;
}) {
  const { t } = useI18n();
  if (tiles.length === 0) return null;
  return (
    <section className="space-y-3">
      <SectionHeader title={t("overview.attention")} count={tiles.length} />
      <Panel className="divide-y divide-border/60 gap-0 py-0">
        {tiles.map((tile) => {
          const startedAt = downSince.get(tile.card.id);
          return (
            <AttentionRow
              key={tile.card.id}
              card={tile.card}
              status={tile.status}
              downForSec={startedAt === undefined ? undefined : (now - Date.parse(startedAt)) / 1000}
            />
          );
        })}
      </Panel>
    </section>
  );
}

function IncidentsSection({
  incidents,
  monitorNames,
  now,
}: {
  incidents: Incident[];
  monitorNames: Map<number, string>;
  now: number;
}) {
  const { t } = useI18n();
  const [view, setView] = useState<"ongoing" | "resolved">("ongoing");
  const [touched, setTouched] = useState(false);
  const ongoingIncidents = useMemo(() => incidents.filter(isOngoing), [incidents]);
  const resolvedIncidents = useMemo(() => incidents.filter((incident) => !isOngoing(incident)), [incidents]);

  // With nothing ongoing, landing on the empty ongoing tab only shows a blank
  // block — fall back to recently resolved when there is anything to show.
  // Latching the fallback into state keeps the tab control honest (its value
  // is the real state) and stops the view flipping back when a new incident
  // appears while the reader is on the resolved list; an explicit tab pick
  // (touched) is always respected.
  useEffect(() => {
    if (!touched && view === "ongoing" && ongoingIncidents.length === 0 && resolvedIncidents.length > 0) {
      setView("resolved");
      setTouched(true);
    }
  }, [touched, view, ongoingIncidents.length, resolvedIncidents.length]);

  if (incidents.length === 0) return null;
  const shownIncidents = view === "ongoing" ? ongoingIncidents : resolvedIncidents;

  return (
    <section id="overview-incidents" className="scroll-mt-6 space-y-3">
      <SectionHeader title={t("overview.incidents")} count={shownIncidents.length}>
        <Tabs
          value={view}
          onValueChange={(value) => {
            setTouched(true);
            setView(value as "ongoing" | "resolved");
          }}
        >
          <TabsList>
            <TabsTrigger value="ongoing">{t("overview.ongoing")}</TabsTrigger>
            <TabsTrigger value="resolved">{t("overview.recentlyResolved")}</TabsTrigger>
          </TabsList>
        </Tabs>
      </SectionHeader>
      {shownIncidents.length === 0 ? (
        <EmptyBlock message={t("overview.noIncidents")} />
      ) : (
        <Panel className="divide-y divide-border/60 gap-0 py-0">
          {shownIncidents.map((incident) => (
            <IncidentRow
              key={incident.id}
              incident={incident}
              name={monitorNames.get(incident.monitorId) ?? `#${incident.monitorId}`}
              now={now}
            />
          ))}
        </Panel>
      )}
    </section>
  );
}

export function OverviewPage() {
  const { t, locale } = useI18n();
  const { data, error, isPending, isFetching, dataUpdatedAt, refetch } = useDashboardQuery(POLL_MS);
  const [filter, setFilter] = useState<Filter>(null);

  const tiles = useMemo(() => {
    return (data?.monitors ?? [])
      .map((card) => ({ card, status: aggregateStatus(card.states, card.probeIds, card.probePolicy) }))
      .sort((a, b) => statusRank(a.status) - statusRank(b.status) || a.card.name.localeCompare(b.card.name));
  }, [data]);

  // A paused monitor is counted on its own, so the status figures describe the
  // monitors that are actually being checked.
  const counts = useMemo(() => {
    const initial: Counts = { up: 0, down: 0, degraded: 0, pending: 0 };
    for (const tile of tiles) if (tile.card.enabled) initial[tile.status] += 1;
    return initial;
  }, [tiles]);

  const incidents = useMemo(() => data?.incidents ?? [], [data]);
  const openIncidents = useMemo(() => incidents.filter(isOngoing), [incidents]);
  const monitorNames = useMemo(
    () => new Map((data?.monitors ?? []).map((monitor) => [monitor.id, monitor.name])),
    [data],
  );
  const pausedCount = tiles.filter((tile) => !tile.card.enabled).length;
  const checkedTotal = tiles.length - pausedCount;
  const checked = tiles.filter((tile) => tile.card.enabled);
  const meanUptime =
    checked.length > 0 ? checked.reduce((sum, tile) => sum + tile.card.uptime24h, 0) / checked.length : undefined;
  // One consistent tick for every relative-time label on the page, taken
  // from the last successful poll rather than Date.now() during render.
  const now = dataUpdatedAt > 0 ? dataUpdatedAt : Date.now();

  // How long each monitor has been down comes from its open incident, which is
  // the only place the console records the start of an outage.
  const downSince = useMemo(() => {
    const earliest = new Map<number, string>();
    for (const incident of openIncidents) {
      const current = earliest.get(incident.monitorId);
      if (!current || incident.startedAt < current) earliest.set(incident.monitorId, incident.startedAt);
    }
    return earliest;
  }, [openIncidents]);

  const attention = tiles.filter((tile) => !tile.card.enabled || ATTENTION.includes(tile.status));

  return (
    <>
      <PageHeader
        title={t("overview.title")}
        description={t("overview.subtitle")}
        actions={
          <div className="flex flex-col items-end gap-1">
            <RefreshButton onRefresh={() => void refetch()} busy={isFetching} />
            {dataUpdatedAt > 0 ? (
              <span className="num text-[11px] text-muted-foreground">
                {t("overview.lastUpdated", { time: new Date(dataUpdatedAt).toLocaleTimeString(locale) })}
              </span>
            ) : null}
          </div>
        }
      />

      {error ? <ErrorBlock error={error} onRetry={() => void refetch()} /> : null}
      {isPending ? <LoadingBlock rows={4} /> : null}

      {data ? (
        <>
          <StatusSummary
            counts={counts}
            paused={pausedCount}
            total={tiles.length}
            checkedTotal={checkedTotal}
            meanUptime={meanUptime}
            openIncidents={openIncidents.length}
            filter={filter}
            onFilter={setFilter}
          />

          <MonitorsSection tiles={tiles} filter={filter} onFilterChange={setFilter} now={now} />
          <AttentionSection tiles={attention} downSince={downSince} now={now} />

          <IncidentsSection incidents={incidents} monitorNames={monitorNames} now={now} />
        </>
      ) : null}
    </>
  );
}

function rowsEmpty(total: number, filter: Filter, t: (key: TranslationKey) => string): string {
  if (total === 0) return t("overview.noMonitors");
  return filter === null ? t("overview.noMonitors") : t("monitors.noMatch");
}
