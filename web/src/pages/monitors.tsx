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
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { MonitorForm } from "@/components/monitor-form";
import { Panel } from "@/components/panel";
import { EmptyBlock, ErrorBlock, LoadingBlock } from "@/components/states";
import { StatusDot } from "@/components/status-badge";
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
    return rows.filter((row) => {
      if (statusFilter !== "all" && row.status !== statusFilter) return false;
      if (kindFilter !== "all" && row.monitor.kind !== kindFilter) return false;
      if (needle === "") return true;
      const haystack = `${row.monitor.name} ${row.monitor.target} ${row.monitor.tags.join(" ")}`.toLowerCase();
      return haystack.includes(needle);
    });
  }, [rows, search, statusFilter, kindFilter]);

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
            <span className={cn(paused && "text-degraded")}>{statusLabel}</span>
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
              <Play />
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
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
            <kbd className="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
              /
            </kbd>
          </div>

          <Popover>
            <PopoverTrigger render={<Button variant="outline" size="icon" aria-label={t("monitors.filter")} />}>
              <SlidersHorizontal />
            </PopoverTrigger>
            <PopoverContent className="flex flex-col gap-3">
              <Select value={statusFilter} onValueChange={(value) => value && setStatusFilter(value)}>
                <SelectTrigger className="w-full" aria-label={t("monitors.filterStatus")}>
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
              <Select value={kindFilter} onValueChange={(value) => value && setKindFilter(value)}>
                <SelectTrigger className="w-full" aria-label={t("monitors.filterKind")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("monitors.allKinds")}</SelectItem>
                  {KINDS.map((kind) => (
                    <SelectItem key={kind} value={kind}>
                      {kind}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </PopoverContent>
          </Popover>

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
                    aria-label={t("monitors.new")}
                  />
                }
              >
                <ChevronDown />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {KINDS.map((kind) => (
                  <DropdownMenuItem key={kind} onSelect={() => openCreate(kind)}>
                    {t("monitors.createKind", { kind })}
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

      {error ? <ErrorBlock error={error} onRetry={reloadBoth} /> : null}
      {monitors.isPending ? <LoadingBlock rows={5} /> : null}

      {monitorList ? (
        visible.length === 0 ? (
          <EmptyBlock message={rows.length === 0 ? t("overview.noMonitors") : t("monitors.noMatch")} />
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
