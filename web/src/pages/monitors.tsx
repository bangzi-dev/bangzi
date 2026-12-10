import {
  ChevronDown,
  ChevronRight,
  MoreHorizontal,
  Pause,
  Pencil,
  Play,
  Plus,
  Search,
  SlidersHorizontal,
  Target,
  Trash2,
  X,
  Zap,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { MonitorForm } from "@/components/monitor-form";
import { Panel } from "@/components/panel";
import { Chip } from "@/components/chip";
import { ActiveFilterBar, type ActiveFilter } from "@/components/filter-bar";
import { EmptyBlock, ErrorBlock, LoadingBlock } from "@/components/states";
import { StatusDot } from "@/components/status-badge";
import { Field, FieldLabel } from "@/components/ui/field";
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
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { formatInterval, formatUptimeDuration } from "@/lib/format";
import { RouteLink } from "@/components/route-link";
import { aggregateStatus, statusRank, type Status } from "@/lib/status";
import { monitorKindLabel } from "@/lib/kind-label";
import { KindIcon } from "@/components/kind-icon";
import type { TranslationKey } from "@/lib/i18n";
import { ROW_ACTION } from "@/lib/styles";
import type { Monitor, MonitorCard, MonitorKind, MonitorState } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { useDashboardQuery } from "@/lib/queries/dashboard";
import { invalidateMonitorQueries, useMonitorsQuery } from "@/lib/queries/monitors";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

const POLL_MS = 20000;
const STATUSES: Status[] = ["up", "down", "degraded", "pending"];
const KINDS: MonitorKind[] = ["http", "tcp", "icmp", "dns", "push", "plugin"];

type Row = { monitor: Monitor; card?: MonitorCard; status: Status; upForSec?: number };

// The streak is only meaningful while every location is up, and it is as long
// as the location that came back last.
function upForSeconds(states: MonitorState[], status: Status, now: number): number | undefined {
  if (status !== "up" || states.length === 0) return undefined;
  const since = states.map((state) => state.upSince);
  if (since.some((value) => value === undefined)) return undefined;
  const latest = Math.max(...since.map((value) => Date.parse(value as string)));
  if (Number.isNaN(latest)) return undefined;
  return (now - latest) / 1000;
}

export function MonitorsPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const monitors = useMonitorsQuery(POLL_MS);
  const dashboard = useDashboardQuery(POLL_MS);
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
  const [sort, setSort] = useState<"status" | "uptime" | "latency" | "name">("status");
  const [collapsed, setCollapsed] = useState<ReadonlySet<string | null>>(new Set());
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Monitor | undefined>(undefined);
  const [presetKind, setPresetKind] = useState<MonitorKind | undefined>(undefined);
  const [deleting, setDeleting] = useState<Monitor | undefined>(undefined);
  const [busyId, setBusyId] = useState<number | null>(null);
  const searchRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) return;
      const target = event.target as HTMLElement | null;
      if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)) return;
      event.preventDefault();
      searchRef.current?.focus();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  const rows = useMemo<Row[]>(() => {
    const cards = new Map((dashboard.data?.monitors ?? []).map((card) => [card.id, card]));
    const now = Date.now();
    return (monitors.data ?? [])
      .map((monitor) => {
        const card = cards.get(monitor.id);
        const status = aggregateStatus(card?.states ?? [], card?.uptime24h);
        return { monitor, card, status, upForSec: upForSeconds(card?.states ?? [], status, now) };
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
    return [...filtered].sort((a, b) => {
      if (sort === "name") return a.monitor.name.localeCompare(b.monitor.name);
      if (sort === "uptime") return (a.card?.uptime24h ?? 0) - (b.card?.uptime24h ?? 0);
      return (a.card?.avgLatency24h ?? Infinity) - (b.card?.avgLatency24h ?? Infinity);
    });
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
      toast.error(errorMessage(cause));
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
      toast.error(errorMessage(cause));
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
      toast.error(errorMessage(cause));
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
    return (
      <div key={monitor.id} className="relative flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/40">
        <StatusDot status={status} paused={paused} />

        <div className="min-w-0 flex-1">
          <RouteLink
            route={{ name: "monitor", id: monitor.id }}
            className="block truncate font-medium after:absolute after:inset-0 hover:underline"
          >
            {monitor.name}
          </RouteLink>
          <p className="truncate text-xs text-muted-foreground">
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
          <span className="hidden items-center gap-1.5 text-xs text-degraded sm:inline-flex">
            <Pause className="size-3.5" />
            {t("monitors.paused")}
          </span>
        ) : null}

        <span className="num hidden items-center gap-1.5 text-xs text-muted-foreground sm:inline-flex">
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
              onSelect={() => {
                setEditing(monitor);
                setPresetKind(undefined);
                setFormOpen(true);
              }}
            >
              <Pencil />
              {t("action.edit")}
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => void toggleEnabled(monitor, !monitor.enabled)}>
              {monitor.enabled ? <Pause /> : <Play />}
              {monitor.enabled ? t("monitors.pause") : t("monitors.resume")}
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => void runCheck(monitor)}>
              <Zap />
              {t("action.checkNow")}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onSelect={() => setDeleting(monitor)}>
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
          <div className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              ref={searchRef}
              className="w-56 pl-8 pr-8 sm:w-64"
              placeholder={t("monitors.searchPlaceholder")}
              aria-label={t("action.search")}
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
            {search ? (
              <button
                type="button"
                onClick={() => setSearch("")}
                aria-label={t("monitors.clearSearch")}
                className="absolute top-1/2 right-1.5 flex size-6 -translate-y-1/2 items-center justify-center rounded-full text-muted-foreground hover:bg-muted hover:text-foreground"
              >
                <X className="size-3.5" />
              </button>
            ) : (
              <kbd className="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                /
              </kbd>
            )}
          </div>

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
                    {KINDS.map((kind) => (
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

          <div className="flex items-center gap-2">
            <label htmlFor="monitor-sort" className="hidden text-xs text-muted-foreground sm:block">
              {t("filter.sort")}
            </label>
            <Select value={sort} onValueChange={(value) => value && setSort(value as typeof sort)}>
              <SelectTrigger id="monitor-sort" size="sm" className="w-36" aria-label={t("overview.sortBy")}>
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
                {KINDS.map((kind) => (
                  <DropdownMenuItem key={kind} onSelect={() => openCreate(kind)}>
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
          <Panel className="divide-y divide-border/60 py-0">{visible.map(renderRow)}</Panel>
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
          presetKind={presetKind}
          onSaved={() => void invalidateMonitorQueries(queryClient, editing?.id)}
        />
      ) : null}

      <AlertDialog open={deleting !== undefined} onOpenChange={(open) => !open && setDeleting(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("monitors.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("monitors.deleteConfirm", { name: deleting?.name ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={busyId !== null}
              onClick={() => deleting && void remove(deleting)}
            >
              {t("action.delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
