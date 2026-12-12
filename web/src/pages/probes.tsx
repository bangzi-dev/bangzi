import { Pencil, Plus, Search, Trash2 } from "lucide-react";
import { lazy, Suspense, useEffect, useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import { Panel } from "@/components/panel";
import { OutdatedChip, PresenceBadge, presenceOf, type ProbePresence } from "@/components/probe-presence";
import { SecretReveal } from "@/components/secret-reveal";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { formatLatency, formatPercent, formatRelativeTime } from "@/lib/format";
import {
  invalidateProbeQueries,
  probeDetailQueryOptions,
  probeTrendQueryOptions,
  useProbesQuery,
} from "@/lib/queries/probes";
import { DANGER_ACTION } from "@/lib/styles";
import type { ProbeSummary, ProbeUpdateInput, ProbeWindow } from "@/lib/types";
import type { TranslationKey } from "@/lib/i18n";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";

// The edit and detail dialogs (and the trend chart's recharts) load on first
// open only: the list page's first render should be the fleet view, not
// every per-probe payload and dialog in the bundle.
const ProbeEditDialog = lazy(() =>
  import("@/components/probe-edit-dialog").then((m) => ({ default: m.ProbeEditDialog })),
);
const ProbeDetailDialog = lazy(() =>
  import("@/components/probe-detail-dialog").then((m) => ({ default: m.ProbeDetailDialog })),
);

// Window labels reuse the monitor detail range words (Day/Week/Month) so the
// two pages name the same look-backs the same way.
const PROBE_WINDOWS: ReadonlyArray<{ value: ProbeWindow; label: TranslationKey }> = [
  { value: "24h", label: "monitors.range.day" },
  { value: "7d", label: "monitors.range.week" },
  { value: "30d", label: "monitors.range.month" },
];

function StatCard({ label, value }: { label: string; value: number }) {
  return (
    <Panel className="gap-1.5 p-3 sm:gap-2 sm:p-5">
      <span className="truncate text-xs text-muted-foreground">{label}</span>
      <span className="stat-num text-xl font-semibold sm:text-2xl">{value}</span>
    </Panel>
  );
}

export function ProbesPage() {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const [window, setWindow] = useState<ProbeWindow>("24h");
  // The fleet view is a monitoring surface: poll on the heartbeat cadence so
  // a probe dropping offline shows up without a manual refresh. The tick
  // only re-derives relative times and presence between polls.
  const probes = useProbesQuery(window, 30_000);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 30_000);
    return () => clearInterval(timer);
  }, []);

  const [probeName, setProbeName] = useState("");
  const [probeLocation, setProbeLocation] = useState("");
  const [token, setToken] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);

  const [editing, setEditing] = useState<ProbeSummary | null>(null);

  const [deleting, setDeleting] = useState<ProbeSummary | null>(null);
  const [detailID, setDetailID] = useState<string | null>(null);
  const [filter, setFilter] = useState("");

  const list = probes.data ?? [];
  const normalizedFilter = filter.trim().toLowerCase();
  const visible =
    normalizedFilter === ""
      ? list
      : list.filter(
          (probe) =>
            probe.name.toLowerCase().includes(normalizedFilter) ||
            probe.location.toLowerCase().includes(normalizedFilter),
        );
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

  const openEdit = (probe: ProbeSummary) => setEditing(probe);

  // Warm the cache for the dialog a row action is about to open, so the
  // lazy chunk and its fetch race the click instead of following it. The
  // edit dialog always reads the 24h-keyed detail; the detail dialog uses
  // the currently selected window plus its fixed 24h trend.
  const prefetchForEdit = (probe: ProbeSummary) => {
    void queryClient.prefetchQuery(probeDetailQueryOptions(probe.id, "24h"));
  };
  const prefetchForDetail = (probe: ProbeSummary) => {
    void queryClient.prefetchQuery(probeDetailQueryOptions(probe.id, window));
    void queryClient.prefetchQuery(probeTrendQueryOptions(probe.id, "24h"));
  };

  // The edit dialog owns its busy/error state and its form; the page only
  // applies the save. A failure throws so the dialog stays open with the
  // operator's input intact.
  const saveProbe = async (id: string, input: ProbeUpdateInput) => {
    await api.updateProbe(id, input);
    toast(t("probes.updated"));
    void invalidateProbeQueries(queryClient);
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
              <TabsList aria-label={t("probes.window")}>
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

      <div className="grid grid-cols-3 gap-3 lg:grid-cols-6">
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
        {!probes.isPending && list.length > 0 ? (
          <div className="flex items-center gap-2 border-b px-4 py-3">
            <Search className="size-4 shrink-0 text-muted-foreground" />
            <Input
              className="max-w-xs flex-1"
              placeholder={`${t("action.search")}…`}
              aria-label={t("action.search")}
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
            />
            {normalizedFilter !== "" ? (
              <span className="num text-xs text-muted-foreground">
                {visible.length}/{list.length}
              </span>
            ) : null}
          </div>
        ) : null}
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
          <div className="flex flex-col items-center gap-3 p-8 text-center">
            <p className="text-sm text-muted-foreground">{t("probes.empty")}</p>
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus />
              {t("probes.newProbe")}
            </Button>
          </div>
        ) : null}
        {!probes.isPending && list.length > 0 && visible.length === 0 ? (
          <div className="p-5">
            <EmptyBlock message={t("probes.noMatch")} />
          </div>
        ) : null}
        {!probes.isPending && visible.length > 0 ? (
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
              {visible.map((probe) => (
                <TableRow key={probe.id}>
                  <TableCell>
                    <button
                      type="button"
                      className="font-medium hover:underline"
                      onClick={() => setDetailID(probe.id)}
                      onMouseEnter={() => prefetchForDetail(probe)}
                      onFocus={() => prefetchForDetail(probe)}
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
                      onMouseEnter={() => prefetchForEdit(probe)}
                      onFocus={() => prefetchForEdit(probe)}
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

      {editing ? (
        <Suspense fallback={null}>
          <ProbeEditDialog
            key={editing.id}
            probeID={editing.id}
            fallbackName={editing.name}
            onClose={() => setEditing(null)}
            onSave={saveProbe}
          />
        </Suspense>
      ) : null}

      {detailID ? (
        <Suspense fallback={null}>
          <ProbeDetailDialog
            probeID={detailID}
            probeName={list.find((probe) => probe.id === detailID)?.name}
            window={window}
            onClose={() => setDetailID(null)}
          />
        </Suspense>
      ) : null}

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
