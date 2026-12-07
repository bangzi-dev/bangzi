import { Pencil, Plus, RefreshCw, Search, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { KindTag } from "@/components/kind-tag";
import { MonitorForm } from "@/components/monitor-form";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader } from "@/components/states";
import { StatusIcon, StatusMeter } from "@/components/status-badge";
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
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { formatLatency, formatPercent } from "@/lib/format";
import { routeHref } from "@/lib/router";
import { aggregateStatus, statusRank, type Status } from "@/lib/status";
import type { Monitor, MonitorCard } from "@/lib/types";
import { useAsync } from "@/lib/use-async";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";

const POLL_MS = 20000;
const STATUSES: Status[] = ["up", "down", "degraded", "pending"];
const KINDS = ["http", "tcp", "icmp", "dns", "push", "plugin"] as const;

type Row = { monitor: Monitor; card?: MonitorCard; status: Status };

export function MonitorsPage() {
  const { t, locale } = useI18n();
  const { toast } = useToast();
  const { data, error, loading, reload } = useAsync(() => Promise.all([api.monitors(), api.dashboard()]), [], {
    pollMs: POLL_MS,
  });
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [kindFilter, setKindFilter] = useState("all");
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Monitor | undefined>(undefined);
  const [deleting, setDeleting] = useState<Monitor | undefined>(undefined);
  const [busyId, setBusyId] = useState<number | null>(null);

  const rows = useMemo<Row[]>(() => {
    const cards = new Map((data?.[1].monitors ?? []).map((card) => [card.id, card]));
    return (data?.[0] ?? [])
      .map((monitor) => {
        const card = cards.get(monitor.id);
        return { monitor, card, status: aggregateStatus(card?.states ?? [], card?.uptime24h) };
      })
      .sort((a, b) => statusRank(a.status) - statusRank(b.status) || a.monitor.name.localeCompare(b.monitor.name));
  }, [data]);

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

  const toggleEnabled = async (monitor: Monitor, enabled: boolean) => {
    setBusyId(monitor.id);
    try {
      await api.setMonitorEnabled(monitor.id, enabled);
      reload();
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
    } finally {
      setBusyId(null);
    }
  };

  const remove = async (monitor: Monitor) => {
    setBusyId(monitor.id);
    try {
      await api.deleteMonitor(monitor.id);
      toast({ title: t("monitors.deleted") });
      setDeleting(undefined);
      reload();
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
    } finally {
      setBusyId(null);
    }
  };

  return (
    <>
      <PageHeader
        title={t("monitors.title")}
        description={t("monitors.subtitle")}
        actions={
          <>
            <Button variant="outline" size="sm" onClick={reload}>
              <RefreshCw />
              {t("action.refresh")}
            </Button>
            <Button
              size="sm"
              onClick={() => {
                setEditing(undefined);
                setFormOpen(true);
              }}
            >
              <Plus />
              {t("monitors.new")}
            </Button>
          </>
        }
      />

      {error ? <ErrorBlock error={error} onRetry={reload} /> : null}
      {loading && !data ? <LoadingBlock rows={5} /> : null}

      {data ? (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative min-w-56 flex-1">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                className="pl-8"
                placeholder={t("monitors.searchPlaceholder")}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
            </div>
            <Select value={statusFilter} onValueChange={setStatusFilter}>
              <SelectTrigger className="w-40" aria-label={t("monitors.filterStatus")}>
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
            <Select value={kindFilter} onValueChange={setKindFilter}>
              <SelectTrigger className="w-36" aria-label={t("monitors.filterKind")}>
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
          </div>

          <Card>
            {visible.length === 0 ? (
              <EmptyBlock className="border-0" message={rows.length === 0 ? t("overview.noMonitors") : t("monitors.noMatch")} />
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-8" />
                    <TableHead>{t("monitors.name")}</TableHead>
                    <TableHead>{t("monitors.kind")}</TableHead>
                    <TableHead>{t("overview.locations")}</TableHead>
                    <TableHead className="w-40">{t("monitors.uptime")}</TableHead>
                    <TableHead className="text-right">{t("monitors.latency")}</TableHead>
                    <TableHead className="text-right">{t("monitors.interval")}</TableHead>
                    <TableHead>{t("monitors.enabled")}</TableHead>
                    <TableHead className="w-24 text-right" />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visible.map(({ monitor, card, status }) => (
                    <TableRow key={monitor.id}>
                      <TableCell>
                        <span className="inline-flex" title={t(`status.${status}`)}>
                          <StatusIcon status={status} />
                          <span className="sr-only">{t(`status.${status}`)}</span>
                        </span>
                      </TableCell>
                      <TableCell className="max-w-64">
                        <a href={routeHref({ name: "monitor", id: monitor.id })} className="block truncate font-medium hover:underline">
                          {monitor.name}
                        </a>
                        <span className="block truncate font-mono text-xs text-muted-foreground">{monitor.target}</span>
                      </TableCell>
                      <TableCell>
                        <KindTag kind={monitor.kind} />
                      </TableCell>
                      <TableCell className="num text-xs text-muted-foreground">{monitor.probeIds.length}</TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2">
                          <div className="w-20">
                            <StatusMeter ratio={card?.uptime24h ?? 0} status={status} />
                          </div>
                          <span className="num text-xs">{card ? formatPercent(card.uptime24h, 2, locale) : "—"}</span>
                        </div>
                      </TableCell>
                      <TableCell className="num text-right text-xs">{formatLatency(card?.avgLatency24h)}</TableCell>
                      <TableCell className="num text-right text-xs text-muted-foreground">{monitor.intervalSec}</TableCell>
                      <TableCell>
                        <Switch
                          checked={monitor.enabled}
                          disabled={busyId === monitor.id}
                          aria-label={t("monitors.enabled")}
                          onCheckedChange={(checked) => void toggleEnabled(monitor, checked)}
                        />
                      </TableCell>
                      <TableCell className="text-right">
                        <div className="inline-flex items-center gap-1">
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={t("action.edit")}
                            onClick={() => {
                              setEditing(monitor);
                              setFormOpen(true);
                            }}
                          >
                            <Pencil />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={t("action.delete")}
                            onClick={() => setDeleting(monitor)}
                          >
                            <Trash2 />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </Card>
        </>
      ) : null}

      {formOpen ? (
        <MonitorForm open={formOpen} onOpenChange={setFormOpen} monitor={editing} onSaved={reload} />
      ) : null}

      <AlertDialog open={deleting !== undefined} onOpenChange={(open) => !open && setDeleting(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("monitors.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{t("monitors.deleteConfirm", { name: deleting?.name ?? "" })}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={busyId !== null} onClick={() => deleting && void remove(deleting)}>
              {t("action.delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
