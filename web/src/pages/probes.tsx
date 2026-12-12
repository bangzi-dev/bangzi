import { Pencil, Plus, Trash2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import { toast } from "sonner";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import { Panel } from "@/components/panel";
import { RouteLink } from "@/components/route-link";
import { SecretReveal } from "@/components/secret-reveal";
import { StatusBadge } from "@/components/status-badge";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { Button } from "@/components/ui/button";
import { ChartContainer, ChartTooltip, type ChartConfig } from "@/components/ui/chart";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { formatDateTime, formatLatency, formatPercent, formatRelativeTime } from "@/lib/format";
import { invalidateProbeQueries, useProbeDetailQuery, useProbeTrendQuery, useProbesQuery } from "@/lib/queries/probes";
import { DANGER_ACTION } from "@/lib/styles";
import type { ProbeDetail, ProbeSummary, ProbeWindow } from "@/lib/types";
import type { TranslationKey } from "@/lib/i18n";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";

// A probe holding its event stream writes a heartbeat on every keepalive
// tick (20s); one that lost the stream polls its assignment every 30s, and
// either path touches last-seen through authentication. Three missed cycles
// of grace absorbs a proxy blip without masking a dead probe for long.
const ONLINE_WINDOW_MS = 90_000;

type ProbePresence = "online" | "offline" | "disabled";

// Window labels reuse the monitor detail range words (Day/Week/Month) so the
// two pages name the same look-backs the same way.
const PROBE_WINDOWS: ReadonlyArray<{ value: ProbeWindow; label: TranslationKey }> = [
  { value: "24h", label: "monitors.range.day" },
  { value: "7d", label: "monitors.range.week" },
  { value: "30d", label: "monitors.range.month" },
];

const trendChartConfig: ChartConfig = {
  ok: { label: "status.up", color: "var(--up)" },
  down: { label: "status.down", color: "var(--down)" },
};

function presenceOf(probe: ProbeSummary, now: number): ProbePresence {
  if (!probe.enabled) return "disabled";
  if (probe.lastSeenAt && now - Date.parse(probe.lastSeenAt) <= ONLINE_WINDOW_MS) return "online";
  return "offline";
}

const PRESENCE_STYLES: Record<ProbePresence, string> = {
  online: "bg-up-soft text-up ring-up/25",
  offline: "bg-pending-soft text-pending ring-pending/20",
  disabled: "bg-muted text-muted-foreground ring-border",
};

const PRESENCE_DOT: Record<ProbePresence, string> = {
  online: "bg-up",
  offline: "bg-pending",
  disabled: "bg-muted-foreground",
};

function PresenceBadge({ presence }: { presence: ProbePresence }) {
  const { t } = useI18n();
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset",
        PRESENCE_STYLES[presence],
      )}
    >
      <span className={cn("size-1.5 rounded-full", PRESENCE_DOT[presence])} />
      {t(`probes.${presence}`)}
    </span>
  );
}

function OutdatedChip() {
  const { t } = useI18n();
  return (
    <span className="inline-flex items-center gap-1 rounded-full bg-degraded-soft px-1.5 py-px text-[10px] font-medium text-degraded ring-1 ring-degraded/25 ring-inset">
      {t("probes.outdated")}
    </span>
  );
}

function StatCard({ label, value }: { label: string; value: number }) {
  return (
    <Panel className="gap-2 p-5">
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="stat-num text-2xl font-semibold">{value}</span>
    </Panel>
  );
}

export function ProbesPage() {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const [window, setWindow] = useState<ProbeWindow>("24h");
  const probes = useProbesQuery(window);
  const now = Date.now();

  const [probeName, setProbeName] = useState("");
  const [probeLocation, setProbeLocation] = useState("");
  const [token, setToken] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);

  const [editing, setEditing] = useState<ProbeSummary | null>(null);
  const [editName, setEditName] = useState("");
  const [editLocation, setEditLocation] = useState("");
  const [editEnabled, setEditEnabled] = useState(true);

  const [deleting, setDeleting] = useState<ProbeSummary | null>(null);
  const [detailID, setDetailID] = useState<string | null>(null);

  const list = probes.data ?? [];
  const counts = list.reduce(
    (acc, probe) => {
      const presence = presenceOf(probe, now);
      acc[presence]++;
      acc.assigned += probe.assignedMonitors;
      if (probe.outdated) acc.outdated++;
      return acc;
    },
    { online: 0, offline: 0, disabled: 0, assigned: 0, outdated: 0 } as Record<
      ProbePresence | "assigned" | "outdated",
      number
    >,
  );

  const createProbe = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    try {
      const created = await api.createProbe(probeName.trim(), probeLocation.trim());
      setToken(created.token);
      setProbeName("");
      setProbeLocation("");
      setCreateOpen(false);
      toast(t("probes.createdToast"));
      void invalidateProbeQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusy(false);
    }
  };

  const openEdit = (probe: ProbeSummary) => {
    setEditing(probe);
    setEditName(probe.name);
    setEditLocation(probe.location);
    setEditEnabled(probe.enabled);
  };

  const saveEdit = async (event: FormEvent) => {
    event.preventDefault();
    if (!editing) return;
    setBusy(true);
    try {
      await api.updateProbe(editing.id, {
        name: editName.trim(),
        location: editLocation.trim(),
        enabled: editEnabled,
      });
      setEditing(null);
      toast(t("probes.updated"));
      void invalidateProbeQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusy(false);
    }
  };

  const removeProbe = async (probe: ProbeSummary) => {
    setBusy(true);
    try {
      await api.deleteProbe(probe.id);
      toast(t("probes.deleted"));
      setDeleting(null);
      void invalidateProbeQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <PageHeader
        title={t("probes.title")}
        description={t("probes.subtitle")}
        actions={
          <>
            <Tabs value={window} onValueChange={(value) => setWindow(value as ProbeWindow)}>
              <TabsList>
                {PROBE_WINDOWS.map((option) => (
                  <TabsTrigger key={option.value} value={option.value}>
                    {t(option.label)}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
            <RefreshButton onRefresh={() => void probes.refetch()} busy={probes.isFetching} />
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus />
              {t("probes.newProbe")}
            </Button>
          </>
        }
      />

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
        <StatCard label={t("probes.statTotal")} value={list.length} />
        <StatCard label={t("probes.statOnline")} value={counts.online} />
        <StatCard label={t("probes.statOffline")} value={counts.offline} />
        <StatCard label={t("probes.statDisabled")} value={counts.disabled} />
        <StatCard label={t("probes.statOutdated")} value={counts.outdated} />
        <StatCard label={t("probes.statAssigned")} value={counts.assigned} />
      </div>

      {token ? (
        <SecretReveal
          title={t("probes.token")}
          hint={t("probes.tokenHint")}
          value={token}
          onDismiss={() => setToken(null)}
        />
      ) : null}

      <Panel className="gap-0 py-0">
        {probes.error ? (
          <div className="p-5">
            <ErrorBlock error={probes.error} onRetry={() => void probes.refetch()} />
          </div>
        ) : null}
        {probes.isPending ? (
          <div className="p-5">
            <LoadingBlock rows={2} />
          </div>
        ) : null}
        {!probes.isPending && list.length === 0 ? (
          <div className="p-5">
            <EmptyBlock message={t("probes.empty")} />
          </div>
        ) : null}
        {!probes.isPending && list.length > 0 ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("probes.name")}</TableHead>
                <TableHead className="hidden lg:table-cell">{t("probes.location")}</TableHead>
                <TableHead>{t("probes.status")}</TableHead>
                <TableHead>{t("probes.lastSeen")}</TableHead>
                <TableHead className="hidden md:table-cell">{t("probes.assignedMonitors")}</TableHead>
                <TableHead className="hidden md:table-cell">{t("probes.successRate")}</TableHead>
                <TableHead className="hidden lg:table-cell">{t("probes.avgLatency")}</TableHead>
                <TableHead className="hidden xl:table-cell">{t("plugins.version")}</TableHead>
                <TableHead className="w-24" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.map((probe) => (
                <TableRow key={probe.id}>
                  <TableCell>
                    <button
                      type="button"
                      className="font-medium hover:underline"
                      onClick={() => setDetailID(probe.id)}
                      aria-label={`${t("action.details")}: ${probe.name}`}
                    >
                      {probe.name}
                    </button>
                    <span className="block text-xs text-muted-foreground sm:hidden">{probe.location}</span>
                  </TableCell>
                  <TableCell className="hidden text-xs text-muted-foreground lg:table-cell">{probe.location}</TableCell>
                  <TableCell>
                    <PresenceBadge presence={presenceOf(probe, now)} />
                  </TableCell>
                  <TableCell className="num text-xs text-muted-foreground">
                    {probe.lastSeenAt ? formatRelativeTime(probe.lastSeenAt, now, locale) : t("settings.never")}
                  </TableCell>
                  <TableCell className="num hidden md:table-cell">
                    {probe.assignedMonitors}
                    {probe.assignedMonitors > 0 ? (
                      <span className="block text-[11px] text-muted-foreground">
                        {probe.upMonitors} {t("status.up")} · {probe.downMonitors} {t("status.down")}
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell className="num hidden text-xs md:table-cell">
                    {formatPercent(probe.successRate, 1, locale)}
                    {probe.successRate !== undefined ? (
                      <span className="block text-[11px] text-muted-foreground">
                        {probe.ok}/{probe.checks} {t("probes.checks")}
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell className="num hidden text-xs lg:table-cell">
                    {formatLatency(probe.avgLatencyMs)}
                  </TableCell>
                  <TableCell className="hidden xl:table-cell">
                    <span className="num font-mono text-xs">{probe.version ?? "—"}</span>
                    {probe.outdated ? (
                      <span className="ml-1.5 align-middle">
                        <OutdatedChip />
                      </span>
                    ) : null}
                    <span className="block text-[11px] text-muted-foreground">
                      {t("probes.protocol")} {probe.protocolVersion}
                    </span>
                  </TableCell>
                  <TableCell className="text-right">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`${t("action.edit")}: ${probe.name}`}
                      disabled={busy}
                      onClick={() => openEdit(probe)}
                    >
                      <Pencil />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className={DANGER_ACTION}
                      aria-label={`${t("action.remove")}: ${probe.name}`}
                      disabled={busy}
                      onClick={() => setDeleting(probe)}
                    >
                      <Trash2 />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : null}
      </Panel>

      <Dialog open={createOpen} onOpenChange={(open) => !open && setCreateOpen(false)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("probes.newProbe")}</DialogTitle>
            <DialogDescription>{t("probes.subtitle")}</DialogDescription>
          </DialogHeader>
          <form className="space-y-4" onSubmit={createProbe}>
            <Field>
              <FieldLabel htmlFor="probe-name" required>
                {t("probes.name")}
              </FieldLabel>
              <Input
                id="probe-name"
                placeholder={t("probes.namePlaceholder")}
                value={probeName}
                onChange={(event) => setProbeName(event.target.value)}
                required
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="probe-location" required>
                {t("probes.location")}
              </FieldLabel>
              <Input
                id="probe-location"
                placeholder={t("probes.locationPlaceholder")}
                value={probeLocation}
                onChange={(event) => setProbeLocation(event.target.value)}
                required
              />
            </Field>
            <p className="text-[11px] text-muted-foreground">{t("probes.appliesImmediately")}</p>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" disabled={busy} onClick={() => setCreateOpen(false)}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={busy}>
                <Plus />
                {t("probes.newProbe")}
              </Button>
            </div>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog open={editing !== null} onOpenChange={(open) => !open && setEditing(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {t("probes.edit")} — {editing?.name}
            </DialogTitle>
            <DialogDescription>{t("probes.editHint")}</DialogDescription>
          </DialogHeader>
          <form className="space-y-4" onSubmit={saveEdit}>
            <Field>
              <FieldLabel htmlFor="edit-probe-name" required>
                {t("probes.name")}
              </FieldLabel>
              <Input
                id="edit-probe-name"
                placeholder={t("probes.namePlaceholder")}
                value={editName}
                onChange={(event) => setEditName(event.target.value)}
                required
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="edit-probe-location" required>
                {t("probes.location")}
              </FieldLabel>
              <Input
                id="edit-probe-location"
                placeholder={t("probes.locationPlaceholder")}
                value={editLocation}
                onChange={(event) => setEditLocation(event.target.value)}
                required
              />
            </Field>
            <div className="flex items-center justify-between gap-3">
              <div>
                <p className="text-sm font-medium">{t("probes.enabled")}</p>
                <p className="text-xs text-muted-foreground">{t("probes.enabledHint")}</p>
              </div>
              <Switch aria-label={t("probes.enabled")} checked={editEnabled} onCheckedChange={setEditEnabled} />
            </div>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" disabled={busy} onClick={() => setEditing(null)}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={busy}>
                {t("action.save")}
              </Button>
            </div>
          </form>
        </DialogContent>
      </Dialog>

      <ProbeDetailDialog
        probeID={detailID}
        probeName={list.find((p) => p.id === detailID)?.name}
        window={window}
        onClose={() => setDetailID(null)}
      />

      <ConfirmActionDialog
        open={deleting !== null}
        onCancel={() => setDeleting(null)}
        title={t("action.remove")}
        description={t("probes.deleteConfirm", { name: deleting?.name ?? "" })}
        confirmLabel={t("action.remove")}
        destructive
        busy={busy}
        onConfirm={() => deleting && void removeProbe(deleting)}
      />
    </>
  );
}

function ProbeDetailDialog({
  probeID,
  probeName,
  window,
  onClose,
}: {
  probeID: string | null;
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
    <Dialog open={probeID !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto [overscroll-behavior:contain] sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{detail.data?.name ?? probeName ?? t("probes.title")}</DialogTitle>
          <DialogDescription>{detail.data?.location ?? probeName ?? t("probes.title")}</DialogDescription>
        </DialogHeader>
        {detail.isPending && probeID !== null ? <LoadingBlock rows={3} /> : null}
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
