import { ArrowRight, Search } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Chip } from "@/components/chip";
import { ActiveFilterBar, type ActiveFilter } from "@/components/filter-bar";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/panel";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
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
import { aggregateStatus, isOngoing, statusRank, type Status } from "@/lib/status";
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
type Sort = "status" | "uptime" | "latency" | "name";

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
  onSelect,
}: {
  label: string;
  value: number;
  status?: Status;
  active?: boolean;
  onSelect?: () => void;
}) {
  return (
    <Panel
      className={cn(
        "relative gap-2 p-5 transition",
        onSelect && "cursor-pointer hover:-translate-y-0.5 hover:ring-brand/40",
        active && "bg-brand-soft ring-brand",
      )}
    >
      <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
        {status ? <StatusDot status={status} className="size-4" /> : null}
        {label}
      </span>
      <span className="num text-2xl font-semibold tracking-tight">{value}</span>
      {onSelect ? (
        <button
          type="button"
          aria-pressed={active}
          aria-label={label}
          onClick={onSelect}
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
      : t(`${headline.key}.${headline.count === 1 ? "one" : "other"}` as TranslationKey, { count: headline.count });

  const toggle = (next: Filter) => onFilter(filter === next ? null : next);

  return (
    <section className="space-y-4">
      <div className="space-y-1">
        <p className="flex items-center gap-2.5 text-sm font-medium">
          <span className="relative flex items-center justify-center">
            {alert ? (
              <span
                className={cn(
                  "absolute inset-0 rounded-full opacity-30 animate-ping",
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
          {t(total === 1 ? "overview.monitorCount.one" : "overview.monitorCount.other", { count: total })}
        </p>
      </div>

      <div className="grid gap-4 sm:grid-cols-3 lg:grid-cols-6">
        <StatCard
          label={t("status.up")}
          value={counts.up}
          status="up"
          active={filter === "up"}
          onSelect={() => toggle("up")}
        />
        <StatCard
          label={t("status.degraded")}
          value={counts.degraded}
          status="degraded"
          active={filter === "degraded"}
          onSelect={() => toggle("degraded")}
        />
        <StatCard
          label={t("status.down")}
          value={counts.down}
          status="down"
          active={filter === "down"}
          onSelect={() => toggle("down")}
        />
        <StatCard
          label={t("status.pending")}
          value={counts.pending}
          status="pending"
          active={filter === "pending"}
          onSelect={() => toggle("pending")}
        />
        <StatCard
          label={t("monitors.paused")}
          value={paused}
          status="pending"
          active={filter === "paused"}
          onSelect={() => toggle("paused")}
        />
        <StatCard
          label={t("overview.openIncidents")}
          value={openIncidents}
          onSelect={() =>
            document.getElementById("overview-incidents")?.scrollIntoView({ behavior: "smooth", block: "start" })
          }
        />
      </div>

      <StatusBar counts={counts} total={total} label={t("overview.byStatus")} />
    </section>
  );
}

function AttentionRow({ card, status, downForSec }: { card: MonitorCard; status: Status; downForSec?: number }) {
  const { t, locale } = useI18n();
  const paused = !card.enabled;
  const statusLabel = paused ? t("monitors.paused") : t(`status.${status}`);
  return (
    <div className="relative flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/40">
      <StatusDot status={status} paused={paused} />
      <div className="min-w-0 flex-1">
        <RouteLink
          route={{ name: "monitor", id: card.id }}
          className="block truncate font-medium after:absolute after:inset-0 hover:underline"
        >
          {card.name}
        </RouteLink>
        <p className="truncate text-xs text-muted-foreground">
          <span className={cn(paused && "text-degraded")}>{statusLabel}</span>
          {downForSec === undefined ? null : <span className="num"> · {formatUptimeDuration(downForSec)}</span>}
        </p>
      </div>
      <span className="num hidden text-xs text-muted-foreground sm:inline">
        {card.states.length === 0 ? EMPTY : formatPercent(card.uptime24h, 2, locale)}
      </span>
      <span className="num hidden items-center gap-1.5 text-xs text-muted-foreground sm:inline-flex">
        {formatInterval(card.intervalSec)}
      </span>
    </div>
  );
}

function MonitorRow({ card, status }: { card: MonitorCard; status: Status }) {
  const { locale } = useI18n();
  const paused = !card.enabled;
  const lastCheck = card.states
    .map((state) => state.lastCheckAt)
    .filter((value): value is string => Boolean(value))
    .sort()
    .at(-1);

  return (
    <div className="relative flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/40">
      <StatusDot status={status} paused={paused} />
      <div className="min-w-0 flex-1">
        <RouteLink
          route={{ name: "monitor", id: card.id }}
          className="block truncate font-medium after:absolute after:inset-0 hover:underline"
        >
          {card.name}
        </RouteLink>
        <p className="truncate font-mono text-xs text-muted-foreground">{card.target}</p>
      </div>
      <div className="hidden w-24 sm:block">
        <StatusMeter ratio={card.uptime24h} status={status} />
      </div>
      <span className="num w-16 text-right text-xs">
        {card.states.length === 0 ? EMPTY : formatPercent(card.uptime24h, 2, locale)}
      </span>
      <span className="num hidden w-20 text-right text-xs text-muted-foreground md:inline">
        {formatLatency(card.avgLatency24h)}
      </span>
      <span className="num hidden w-24 text-right text-xs text-muted-foreground lg:inline">
        {formatRelativeTime(lastCheck, Date.now(), locale)}
      </span>
    </div>
  );
}

function IncidentRow({ incident, name }: { incident: Incident; name: string }) {
  const { t, locale } = useI18n();
  const ongoing = isOngoing(incident);
  const endedAt = incident.resolvedAt ? Date.parse(incident.resolvedAt) : Date.now();
  return (
    <div className="relative flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/40">
      <StatusDot status={ongoing ? "down" : "up"} />
      <div className="min-w-0 flex-1">
        <RouteLink
          route={{ name: "monitor", id: incident.monitorId }}
          className="block truncate font-medium after:absolute after:inset-0 hover:underline"
        >
          {name}
        </RouteLink>
        <p className="truncate text-xs text-muted-foreground" title={incident.lastError ?? undefined}>
          <span className="font-mono">{incident.probeId}</span>
          {ongoing ? (incident.lastError ? ` · ${incident.lastError}` : "") : ` · ${t("overview.recovered")}`}
        </p>
      </div>
      <span className="num hidden text-xs text-muted-foreground sm:inline">
        {formatRelativeTime(incident.startedAt, Date.now(), locale)}
      </span>
      <span className="num w-20 text-right text-xs font-medium">
        {formatDuration((endedAt - Date.parse(incident.startedAt)) / 1000, locale)}
      </span>
    </div>
  );
}

export function OverviewPage() {
  const { t, locale } = useI18n();
  const { data, error, isPending, isFetching, dataUpdatedAt, refetch } = useDashboardQuery(POLL_MS);
  const [filter, setFilter] = useState<Filter>(null);
  const [sort, setSort] = useState<Sort>("status");
  const [incidentView, setIncidentView] = useState<"ongoing" | "resolved">("ongoing");
  const [search, setSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  // "/" focuses the search box from anywhere on the page, unless the user is
  // already typing in a field (the same convention as the monitors page).
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) return;
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable)
      )
        return;
      event.preventDefault();
      searchRef.current?.focus();
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, []);

  const tiles = useMemo(() => {
    return (data?.monitors ?? [])
      .map((card) => ({ card, status: aggregateStatus(card.states, card.uptime24h) }))
      .sort((a, b) => statusRank(a.status) - statusRank(b.status) || a.card.name.localeCompare(b.card.name));
  }, [data]);

  // A paused monitor is counted on its own, so the status figures describe the
  // monitors that are actually being checked.
  const counts = useMemo(() => {
    const initial: Counts = { up: 0, down: 0, degraded: 0, pending: 0 };
    for (const tile of tiles) if (tile.card.enabled) initial[tile.status] += 1;
    return initial;
  }, [tiles]);

  const openIncidents = (data?.incidents ?? []).filter(isOngoing);
  const monitorNames = useMemo(
    () => new Map((data?.monitors ?? []).map((monitor) => [monitor.id, monitor.name])),
    [data],
  );
  const shownIncidents = (data?.incidents ?? []).filter((incident) =>
    incidentView === "ongoing" ? isOngoing(incident) : !isOngoing(incident),
  );
  const pausedCount = tiles.filter((tile) => !tile.card.enabled).length;
  const checkedTotal = tiles.length - pausedCount;
  const checked = tiles.filter((tile) => tile.card.enabled);
  const meanUptime =
    checked.length > 0 ? checked.reduce((sum, tile) => sum + tile.card.uptime24h, 0) / checked.length : undefined;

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
    return [...filtered].sort((a, b) => {
      if (sort === "uptime") return a.card.uptime24h - b.card.uptime24h || a.card.name.localeCompare(b.card.name);
      if (sort === "latency") return (a.card.avgLatency24h ?? Infinity) - (b.card.avgLatency24h ?? Infinity);
      return a.card.name.localeCompare(b.card.name);
    });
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
            onRemove: () => setFilter(null),
          },
        ]),
    ...(search.trim() === ""
      ? []
      : [{ key: "search", label: `${t("filter.search")}: ${search.trim()}`, onRemove: () => setSearch("") }]),
  ];
  const clearFilters = () => {
    setFilter(null);
    setSearch("");
  };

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

          <section className="space-y-3">
            <h2 className="flex items-center gap-2 text-sm font-semibold">
              {t("overview.attention")}
              <Chip className="num">{attention.length}</Chip>
            </h2>
            {attention.length === 0 ? (
              <Panel className="flex-row items-center justify-between gap-3 p-5">
                <span className="flex items-center gap-2.5 text-sm">
                  <StatusDot status="up" />
                  {t("overview.hero.operational")}
                </span>
                <RouteLink
                  route={{ name: "monitors" }}
                  className="inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
                >
                  {t("overview.viewAll")}
                  <ArrowRight className="size-3" />
                </RouteLink>
              </Panel>
            ) : (
              <Panel className="divide-y divide-border/60 py-0">
                {attention.map((tile) => {
                  const startedAt = downSince.get(tile.card.id);
                  return (
                    <AttentionRow
                      key={tile.card.id}
                      card={tile.card}
                      status={tile.status}
                      downForSec={startedAt === undefined ? undefined : (Date.now() - Date.parse(startedAt)) / 1000}
                    />
                  );
                })}
              </Panel>
            )}
          </section>

          <section id="overview-incidents" className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <h2 className="flex items-center gap-2 text-sm font-semibold">
                {t("overview.incidents")}
                <Chip className="num">{shownIncidents.length}</Chip>
              </h2>
              <Tabs value={incidentView} onValueChange={(value) => setIncidentView(value as "ongoing" | "resolved")}>
                <TabsList>
                  <TabsTrigger value="ongoing">{t("overview.ongoing")}</TabsTrigger>
                  <TabsTrigger value="resolved">{t("overview.recentlyResolved")}</TabsTrigger>
                </TabsList>
              </Tabs>
            </div>
            {shownIncidents.length === 0 ? (
              <EmptyBlock message={t("overview.noIncidents")} />
            ) : (
              <Panel className="divide-y divide-border/60 py-0">
                {shownIncidents.map((incident) => (
                  <IncidentRow
                    key={incident.id}
                    incident={incident}
                    name={monitorNames.get(incident.monitorId) ?? `#${incident.monitorId}`}
                  />
                ))}
              </Panel>
            )}
          </section>

          <section className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <h2 className="flex items-center gap-2 text-sm font-semibold">
                {t("overview.monitors")}
                <Chip className="num">{visibleTiles.length}</Chip>
              </h2>
              <div className="flex flex-wrap items-center gap-3">
                <div className="relative">
                  <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    ref={searchRef}
                    className="h-8 w-52 pl-8"
                    placeholder={t("monitors.searchPlaceholder")}
                    aria-label={t("action.search")}
                    value={search}
                    onChange={(event) => setSearch(event.target.value)}
                  />
                  <kbd className="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 rounded border border-border px-1 text-[10px] text-muted-foreground">
                    /
                  </kbd>
                </div>
                <div className="flex items-center gap-2">
                  <label htmlFor="overview-sort" className="text-xs text-muted-foreground">
                    {t("overview.sortBy")}
                  </label>
                  <Select value={sort} onValueChange={(value) => setSort(value as Sort)}>
                    <SelectTrigger id="overview-sort" size="sm" className="w-36" aria-label={t("overview.sortBy")}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="status">{t("monitors.filterStatus")}</SelectItem>
                      <SelectItem value="uptime">{t("monitors.uptime")}</SelectItem>
                      <SelectItem value="latency">{t("monitors.latency")}</SelectItem>
                      <SelectItem value="name">{t("monitors.name")}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <RouteLink
                  route={{ name: "monitors" }}
                  className="inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
                >
                  {t("overview.viewAll")}
                  <ArrowRight className="size-3" />
                </RouteLink>
              </div>
            </div>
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
              <Panel className="divide-y divide-border/60 py-0">
                <div
                  className="flex items-center gap-3 px-4 py-2 text-[11px] font-medium text-muted-foreground"
                  aria-hidden
                >
                  <span className="w-7 shrink-0" />
                  <span className="min-w-0 flex-1">
                    {t("monitors.name")} · {t("overview.colTarget")}
                  </span>
                  <span className="hidden w-24 sm:block">{t("overview.colUptime")}</span>
                  <span className="num w-16 text-right">{t("overview.colUptime")}</span>
                  <span className="num hidden w-20 text-right md:inline">{t("overview.colLatency")}</span>
                  <span className="num hidden w-24 text-right lg:inline">{t("overview.colLastCheck")}</span>
                </div>
                {visibleTiles.map((tile) => (
                  <MonitorRow key={tile.card.id} card={tile.card} status={tile.status} />
                ))}
              </Panel>
            )}
          </section>
        </>
      ) : null}
    </>
  );
}

function rowsEmpty(total: number, filter: Filter, t: (key: TranslationKey) => string): string {
  if (total === 0) return t("overview.noMonitors");
  return filter === null ? t("overview.noMonitors") : t("monitors.noMatch");
}
