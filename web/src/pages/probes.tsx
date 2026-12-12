import { Pencil, Plus, Trash2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import { Panel } from "@/components/panel";
import { RouteLink } from "@/components/route-link";
import { SecretReveal } from "@/components/secret-reveal";
import { StatusBadge } from "@/components/status-badge";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { formatDateTime, formatLatency, formatPercent, formatRelativeTime } from "@/lib/format";
import { invalidateProbeQueries, useProbeDetailQuery, useProbesQuery } from "@/lib/queries/probes";
import { DANGER_ACTION } from "@/lib/styles";
import type { ProbeDetail, ProbeSummary } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";

// A probe holding its event stream writes a heartbeat on every keepalive
// tick (20s); one that lost the stream polls its assignment every 30s, and
// either path touches last-seen through authentication. Three missed cycles
// of grace absorbs a proxy blip without masking a dead probe for long.
const ONLINE_WINDOW_MS = 90_000;

type ProbePresence = "online" | "offline" | "disabled";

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
  const probes = useProbesQuery();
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
      return acc;
    },
    { online: 0, offline: 0, disabled: 0, assigned: 0 } as Record<ProbePresence | "assigned", number>,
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
            <RefreshButton onRefresh={() => void probes.refetch()} busy={probes.isFetching} />
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus />
              {t("probes.newProbe")}
            </Button>
          </>
        }
      />

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        <StatCard label={t("probes.statTotal")} value={list.length} />
        <StatCard label={t("probes.statOnline")} value={counts.online} />
        <StatCard label={t("probes.statOffline")} value={counts.offline} />
        <StatCard label={t("probes.statDisabled")} value={counts.disabled} />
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
                <TableHead className="hidden md:table-cell">{t("probes.successRate24h")}</TableHead>
                <TableHead className="hidden lg:table-cell">{t("probes.avgLatency24h")}</TableHead>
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
                    {formatPercent(probe.successRate24h, 1, locale)}
                    {probe.successRate24h !== undefined ? (
                      <span className="block text-[11px] text-muted-foreground">
                        {probe.ok24h}/{probe.checks24h} {t("probes.checks24h")}
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell className="num hidden text-xs lg:table-cell">
                    {formatLatency(probe.avgLatencyMs24h)}
                  </TableCell>
                  <TableCell className="hidden xl:table-cell">
                    <span className="num font-mono text-xs">{probe.version ?? "—"}</span>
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
  onClose,
}: {
  probeID: string | null;
  probeName?: string;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const detail = useProbeDetailQuery(probeID);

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
        <DetailField label={t("probes.successRate24h")}>
          <span className="num">
            {formatPercent(data.successRate24h, 1, locale)}
            {data.successRate24h !== undefined ? (
              <span className="text-xs text-muted-foreground">
                {" "}
                ({data.ok24h}/{data.checks24h} {t("probes.checks24h")})
              </span>
            ) : null}
          </span>
        </DetailField>
        <DetailField label={t("probes.avgLatency24h")}>
          <span className="num">{formatLatency(data.avgLatencyMs24h)}</span>
        </DetailField>
        <DetailField label={t("probes.lastResult")}>
          {data.lastResultAt ? formatRelativeTime(data.lastResultAt, Date.now(), locale) : t("settings.never")}
        </DetailField>
      </dl>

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

function DetailField({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 truncate">{children}</dd>
    </div>
  );
}
