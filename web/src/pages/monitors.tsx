import {
  ChevronDown,
  CopyPlus,
  ChevronRight,
  MoreHorizontal,
  Pause,
  Pencil,
  Play,
  Plus,
  SlidersHorizontal,
  Target,
  Trash2,
  Zap,
} from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { MonitorForm } from "@/components/monitor-form";
import { Panel } from "@/components/panel";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import { Chip } from "@/components/chip";
import { ActiveFilterBar, type ActiveFilter } from "@/components/filter-bar";
import { SearchInput, useSearchShortcut } from "@/components/search-input";
import { MonitorSortSelect } from "@/components/monitor-sort-select";
import { EmptyBlock, ErrorBlock, LoadingBlock } from "@/components/states";
import { StatusDot } from "@/components/status-badge";
import { Field, FieldLabel } from "@/components/ui/field";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { formatInterval, formatUptimeDuration } from "@/lib/format";
import { RouteLink } from "@/components/route-link";
import {
  aggregateStatus,
  compareMonitors,
  statusRank,
  upForSeconds,
  type MonitorSort,
  type Status,
} from "@/lib/status";
import { MONITOR_KINDS, monitorKindLabel } from "@/lib/kind-label";
import { KindIcon } from "@/components/kind-icon";
import type { TranslationKey } from "@/lib/i18n";
import { ROW_ACTION } from "@/lib/styles";
import type { Monitor, MonitorCard, MonitorKind } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { useDashboardQuery } from "@/lib/queries/dashboard";
import { invalidateMonitorQueries, MONITOR_POLL_MS, useMonitorsQuery } from "@/lib/queries/monitors";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

const STATUSES: Status[] = ["up", "down", "degraded", "pending"];

type Row = { monitor: Monitor; card?: MonitorCard; status: Status; upForSec?: number };

export function MonitorsPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const monitors = useMonitorsQuery(MONITOR_POLL_MS);
  const dashboard = useDashboardQuery(MONITOR_POLL_MS);
  const monitorList = monitors.data;
  const error = monitors.error ?? dashboard.error;
  const reloadBoth = () => {
    void monitors.refetch();
    void dashboard.refetch();
  };
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [kindFilter, setKindFilter] = useState("all");
  const [view, setView] = useState<"groups" | "all">("groups");
  const [sort, setSort] = useState<MonitorSort>("status");
  const [collapsed, setCollapsed] = useState<ReadonlySet<string | null>>(new Set());
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Monitor | undefined>(undefined);
  const [cloning, setCloning] = useState<Monitor | undefined>(undefined);
  const [presetKind, setPresetKind] = useState<MonitorKind | undefined>(undefined);
  const [deleting, setDeleting] = useState<Monitor | undefined>(undefined);
  const [busyId, setBusyId] = useState<number | null>(null);
  const searchRef = useRef<HTMLInputElement>(null);

  useSearchShortcut(searchRef);

  const rows = useMemo<Row[]>(() => {
    const cards = new Map((dashboard.data?.monitors ?? []).map((card) => [card.id, card]));
    const now = Date.now();
    return (monitors.data ?? [])
      .map((monitor) => {
        const card = cards.get(monitor.id);
        const status = aggregateStatus(card?.states ?? [], card?.probeIds, card?.probePolicy);
        return { monitor, card, status, upForSec: upForSeconds(card?.states ?? [], card?.probeIds ?? [], now) };
      })
      .sort((a, b) => statusRank(a.status) - statusRank(b.status) || a.monitor.name.localeCompare(b.monitor.name));
  }, [monitors.data, dashboard.data]);

  const visible = useMemo(() => {
    const needle = search.trim().toLowerCase();
    const filtered = rows.filter((row) => {
      if (statusFilter !== "all" && row.status !== statusFilter) return false;
      if (kindFilter !== "all" && row.monitor.kind !== kindFilter) return false;
      if (needle === "") return true;
      const haystack = `${row.monitor.name} ${row.monitor.target} ${row.monitor.tags.join(" ")}`.toLowerCase();
      return haystack.includes(needle);
    });
    if (sort === "status") return filtered;
    const byMonitor = (row: Row) => ({
      name: row.monitor.name,
      uptime24h: row.card?.uptime24h,
      avgLatency24h: row.card?.avgLatency24h,
      status: row.status,
    });
    return [...filtered].sort((a, b) => compareMonitors(sort, byMonitor(a), byMonitor(b)));
  }, [rows, search, statusFilter, kindFilter, sort]);

  // A monitor without tags has no group, so the key is null rather than a
  // sentinel string that a tag could collide with.
  const groups = useMemo(() => {
    const byGroup = new Map<string | null, Row[]>();
    for (const row of visible) {
      const key = row.monitor.tags[0] ?? null;
      const bucket = byGroup.get(key);
      if (bucket) bucket.push(row);
      else byGroup.set(key, [row]);
    }
    return [...byGroup.entries()].sort(([a], [b]) => {
      if (a === null) return 1;
      if (b === null) return -1;
      return a.localeCompare(b);
    });
  }, [visible]);

  const openCreate = (kind?: MonitorKind) => {
    setEditing(undefined);
    setCloning(undefined);
    setPresetKind(kind);
    setFormOpen(true);
  };

  const toggleEnabled = async (monitor: Monitor, enabled: boolean) => {
    setBusyId(monitor.id);
    try {
      await api.setMonitorEnabled(monitor.id, enabled);
      toast(enabled ? t("monitors.resumedToast") : t("monitors.pausedToast"));
      void invalidateMonitorQueries(queryClient, monitor.id);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusyId(null);
    }
  };

  const runCheck = async (monitor: Monitor) => {
    setBusyId(monitor.id);
    try {
      await api.checkMonitor(monitor.id);
      toast(t("monitors.checkQueued"));
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusyId(null);
    }
  };

  const remove = async (monitor: Monitor) => {
    setBusyId(monitor.id);
    try {
      await api.deleteMonitor(monitor.id);
      toast(t("monitors.deleted"));
      setDeleting(undefined);
      void invalidateMonitorQueries(queryClient, monitor.id);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusyId(null);
    }
  };

  const toggleGroup = (key: string | null) => {
    setCollapsed((current) => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };

  const clearAllFilters = () => {
    setSearch("");
    setStatusFilter("all");
    setKindFilter("all");
  };
  const activeFilters: ActiveFilter[] = [
    ...(statusFilter === "all"
      ? []
      : [
          {
            key: "status",
            label: `${t("filter.status")}: ${t(`status.${statusFilter}` as TranslationKey)}`,
            onRemove: () => setStatusFilter("all"),
          },
        ]),
    ...(kindFilter === "all"
      ? []
      : [
          {
            key: "kind",
            label: `${t("filter.kind")}: ${monitorKindLabel(t, kindFilter)}`,
            onRemove: () => setKindFilter("all"),
          },
        ]),
    ...(search.trim() === ""
      ? []
      : [{ key: "search", label: `${t("filter.search")}: ${search.trim()}`, onRemove: () => setSearch("") }]),
  ];

  const renderRow = ({ monitor, status, upForSec }: Row) => {
    const paused = !monitor.enabled;
    const statusLabel = paused ? t("monitors.paused") : t(`status.${status}`);
    const streak = upForSec === undefined ? undefined : formatUptimeDuration(upForSec);
    // Fixed height: the meta line gains and loses the up-streak text as a
    // monitor flips between up and degraded, and browsers wrap inline
    // content differently at narrow widths, so a content-sized row visibly
    // changed height from one monitor to the next. Both lines are single-
    // line truncated, so the row can promise one height (name + meta +
    // breathing room) and every row in both views renders exactly it.
    return (
      <div key={monitor.id} className="relative flex h-15 items-center gap-3 px-4 transition-colors hover:bg-muted/40">
        <StatusDot status={status} paused={paused} />

        <div className="min-w-0 flex-1">
          <RouteLink
            route={{ name: "monitor", id: monitor.id }}
            className="block truncate leading-5 font-medium after:absolute after:inset-0 hover:underline"
          >
            {monitor.name}
          </RouteLink>
          <p className="truncate text-xs leading-4 text-muted-foreground">
            <span
              className={
                paused ? undefined : cn(status === "down" && "text-down", status === "degraded" && "text-degraded")
              }
            >
              {statusLabel}
            </span>
            <span> · {monitorKindLabel(t, monitor.kind)}</span>
            {monitor.target ? <span className="font-mono"> · {monitor.target}</span> : null}
            {streak ? <span className="num"> · {streak}</span> : null}
          </p>
        </div>

        {paused ? (
          <span className="hidden shrink-0 items-center gap-1.5 text-xs text-degraded sm:inline-flex">
            <Pause className="size-3.5" />
            {t("monitors.paused")}
          </span>
        ) : null}

        <span className="num hidden shrink-0 items-center gap-1.5 text-xs text-muted-foreground sm:inline-flex">
          <Target className="size-3.5" />
          {formatInterval(monitor.intervalSec)}
        </span>

        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                className={cn("relative z-10", ROW_ACTION)}
                aria-label={t("monitors.rowActions")}
                disabled={busyId === monitor.id}
              />
            }
          >
            <MoreHorizontal />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem
              onClick={() => {
                setEditing(monitor);
                setCloning(undefined);
                setPresetKind(undefined);
                setFormOpen(true);
              }}
            >
              <Pencil />
              {t("action.edit")}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => void toggleEnabled(monitor, !monitor.enabled)}>
              {monitor.enabled ? <Pause /> : <Play />}
              {monitor.enabled ? t("monitors.pause") : t("monitors.resume")}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => void runCheck(monitor)}>
              <Zap />
              {t("action.checkNow")}
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={() => {
                setEditing(undefined);
                setCloning(monitor);
                setPresetKind(undefined);
                setFormOpen(true);
              }}
            >
              <CopyPlus />
              {t("monitors.clone")}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onClick={() => setDeleting(monitor)}>
              <Trash2 />
              {t("action.delete")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    );
  };

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="text-2xl font-semibold tracking-tight">{t("monitors.title")}</h1>

        <div className="flex flex-wrap items-center gap-2">
          <SearchInput
            value={search}
            onChange={setSearch}
            placeholder={t("monitors.searchPlaceholder")}
            inputRef={searchRef}
            className="w-56 sm:w-64"
          />

          <Popover>
            <PopoverTrigger
              render={<Button variant="outline" size="icon" className="relative" aria-label={t("monitors.filter")} />}
            >
              <SlidersHorizontal />
              {activeFilters.length > 0 ? (
                <span className="num absolute -top-1.5 -right-1.5 flex size-4.5 items-center justify-center rounded-full bg-brand text-[10px] font-semibold text-white">
                  {activeFilters.length}
                </span>
              ) : null}
            </PopoverTrigger>
            <PopoverContent className="flex flex-col gap-3">
              <Field>
                <FieldLabel htmlFor="monitor-filter-status">{t("monitors.filterStatus")}</FieldLabel>
                <Select value={statusFilter} onValueChange={(value) => value && setStatusFilter(value)}>
                  <SelectTrigger id="monitor-filter-status" className="w-full" aria-label={t("monitors.filterStatus")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">{t("monitors.allStatuses")}</SelectItem>
                    {STATUSES.map((status) => (
                      <SelectItem key={status} value={status}>
                        {t(`status.${status}`)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor="monitor-filter-kind">{t("monitors.filterKind")}</FieldLabel>
                <Select value={kindFilter} onValueChange={(value) => value && setKindFilter(value)}>
                  <SelectTrigger id="monitor-filter-kind" className="w-full" aria-label={t("monitors.filterKind")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">{t("monitors.allKinds")}</SelectItem>
                    {MONITOR_KINDS.map((kind) => (
                      <SelectItem key={kind} value={kind}>
                        <span className="flex items-center gap-2">
                          <KindIcon kind={kind} />
                          {monitorKindLabel(t, kind)}
                        </span>
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </PopoverContent>
          </Popover>

          <MonitorSortSelect value={sort} onChange={setSort} />

          <div className="flex items-center">
            <Button size="default" className="rounded-r-none" onClick={() => openCreate()}>
              <Plus />
              {t("monitors.new")}
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    size="default"
                    className="rounded-l-none border-l border-primary-foreground/20 px-2"
                    aria-label={t("monitors.newByKind")}
                  />
                }
              >
                <ChevronDown />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {MONITOR_KINDS.map((kind) => (
                  <DropdownMenuItem key={kind} onClick={() => openCreate(kind)}>
                    <KindIcon kind={kind} />
                    {t("monitors.createKind", { kind: monitorKindLabel(t, kind) })}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
      </div>

      <Tabs value={view} onValueChange={(value) => setView(value as "groups" | "all")}>
        <TabsList variant="line" className="w-full justify-start border-b border-border/60">
          <TabsTrigger value="groups" className="flex-none">
            {t("monitors.groups")}
          </TabsTrigger>
          <TabsTrigger value="all" className="flex-none">
            {t("monitors.allMonitors")}
          </TabsTrigger>
        </TabsList>
      </Tabs>
      <div className="flex items-center justify-end gap-3">
        {view === "groups" ? (
          <>
            <button
              type="button"
              className="text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
              onClick={() => setCollapsed(new Set())}
            >
              {t("monitors.expandAll")}
            </button>
            <button
              type="button"
              className="text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
              onClick={() => setCollapsed(new Set(groups.map(([key]) => key)))}
            >
              {t("monitors.collapseAll")}
            </button>
          </>
        ) : null}
      </div>

      <ActiveFilterBar filters={activeFilters} onClearAll={clearAllFilters} />

      {error ? <ErrorBlock error={error} onRetry={reloadBoth} /> : null}
      {monitors.isPending ? <LoadingBlock rows={5} variant="table" /> : null}

      {monitorList ? (
        visible.length === 0 ? (
          <EmptyBlock
            message={rows.length === 0 ? t("overview.noMonitors") : t("monitors.noMatch")}
            action={
              rows.length === 0 ? (
                <Button size="sm" onClick={() => openCreate()}>
                  <Plus />
                  {t("monitors.new")}
                </Button>
              ) : (
                <Button size="sm" variant="outline" onClick={clearAllFilters}>
                  {t("filter.clearAll")}
                </Button>
              )
            }
          />
        ) : view === "all" ? (
          <Panel className="divide-y divide-border/60 gap-0 py-0">{visible.map(renderRow)}</Panel>
        ) : (
          <div className="space-y-4">
            {groups.map(([key, groupRows]) => {
              const isCollapsed = collapsed.has(key);
              const label = key ?? t("monitors.ungrouped");
              return (
                <Panel key={key ?? "ungrouped"} className="gap-0 py-0">
                  <button
                    type="button"
                    onClick={() => toggleGroup(key)}
                    aria-expanded={!isCollapsed}
                    className="flex w-full items-center gap-2 px-4 py-3 text-left text-sm text-muted-foreground transition-colors hover:text-foreground"
                  >
                    <ChevronRight className={cn("size-4 transition-transform", !isCollapsed && "rotate-90")} />
                    {label}
                    <Chip className="num">{groupRows.length}</Chip>
                  </button>
                  {isCollapsed ? null : (
                    <div className="divide-y divide-border/60 border-t border-border/60">
                      {groupRows.map(renderRow)}
                    </div>
                  )}
                </Panel>
              );
            })}
          </div>
        )
      ) : null}

      {formOpen ? (
        <MonitorForm
          open={formOpen}
          onOpenChange={setFormOpen}
          monitor={editing}
          cloneFrom={cloning}
          presetKind={presetKind}
          onSaved={() => void invalidateMonitorQueries(queryClient, editing?.id)}
        />
      ) : null}

      <ConfirmActionDialog
        open={deleting !== undefined}
        onCancel={() => setDeleting(undefined)}
        title={t("monitors.deleteTitle")}
        description={t("monitors.deleteConfirm", { name: deleting?.name ?? "" })}
        confirmLabel={t("action.delete")}
        destructive
        busy={busyId !== null}
        onConfirm={() => deleting && void remove(deleting)}
      />
    </>
  );
}
