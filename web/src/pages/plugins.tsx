import { Download, ExternalLink, LoaderCircle, RotateCcw, Search, Trash2, X } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { Chip } from "@/components/chip";
import { MarketError } from "@/components/market-error";
import { PluginIcon } from "@/components/plugin-icon";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { Panel } from "@/components/panel";
import { Button } from "@/components/ui/button";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Field, FieldLabel } from "@/components/ui/field";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import type { TranslationKey } from "@/lib/i18n";
import { classifyMarketError, describeMarketFailure } from "@/lib/market-error";
import { localizeDocument, pickLocalized } from "@/lib/plugin-i18n";
import type { MarketEntry, PluginInfo } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { invalidatePluginQueries, useMarketQuery, usePluginQuery, usePluginsQuery } from "@/lib/queries/plugins";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { PLUGIN_KINDS, pluginKindLabel } from "@/lib/kind-label";
import { PluginKindIcon } from "@/components/kind-icon";
import { toast } from "sonner";
import { DANGER_ACTION } from "@/lib/styles";

const ALL_KINDS = "all";

type Translate = (key: TranslationKey, params?: Record<string, string | number>) => string;

// A market failure carries the addresses the server tried, which is noise in a
// toast; the grouped sentence says what to do next instead. Anything without
// that classification — a rejected manifest, a disabled toggle — keeps its own
// message.
function reportFailure(t: Translate, cause: unknown) {
  const failure = classifyMarketError(cause);
  if (failure.attempts.length === 0) {
    toast.error(errorMessage(cause, () => t("state.networkError")));
    return;
  }
  toast.error(t("plugins.marketError.title"), { description: describeMarketFailure(t, failure) });
}

function SourceBadge({ source }: { source: string }) {
  const { t } = useI18n();
  if (source === "official") return <Chip variant="ink">{t("plugins.official")}</Chip>;
  if (source === "community") return <Chip>{t("plugins.community")}</Chip>;
  return <Chip>{t("plugins.local")}</Chip>;
}

function PermissionList({ permissions }: { permissions: string[] }) {
  const { t } = useI18n();
  if (permissions.length === 0) return <p className="text-xs text-muted-foreground">{t("plugins.noPermissions")}</p>;
  return (
    <ul className="flex flex-wrap gap-1">
      {permissions.map((permission) => (
        <li key={permission} className="rounded-md bg-muted px-2 py-0.5 font-mono text-[11px] text-foreground/80">
          {permission}
        </li>
      ))}
    </ul>
  );
}

/** Action content with its in-flight state: spinner + progress label while
 * busy, the idle icon+label otherwise. One rendering for row buttons and
 * confirmation dialogs alike, so the busy state cannot drift between them. */
function BusyLabel({ busy, busyText, children }: { busy: boolean; busyText: string; children: ReactNode }) {
  if (!busy) return <>{children}</>;
  return (
    <>
      <LoaderCircle className="animate-spin" />
      {busyText}
    </>
  );
}

// What the index itself declares this entry will ask for. The manifest stays
// authoritative, so when the index declares nothing the dialog says so
// instead of presenting an empty list as "no permissions".
function EntryPermissions({ entry }: { entry: MarketEntry }) {
  const { t } = useI18n();
  return (
    <div className="space-y-1.5">
      <h4 className="text-[13px] font-medium">{t("plugins.permissionsTitle")}</h4>
      {entry.permissions && entry.permissions.length > 0 ? (
        <PermissionList permissions={entry.permissions} />
      ) : (
        <p className="text-xs text-muted-foreground">{t("plugins.permissionsUnknown")}</p>
      )}
    </div>
  );
}

// One label/value row of the detail panel: fixed label column so every
// value starts at the same x, value takes the rest and wraps anywhere.
function MetaRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline gap-3 px-3 py-2">
      <dt className="w-[5.25rem] shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 flex-1 font-medium [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

function DetailDialog({
  pluginId,
  entry,
  onClose,
  onChanged,
  onInstall,
}: {
  pluginId: string | null;
  entry: MarketEntry | null;
  onClose: () => void;
  onChanged: () => void;
  onInstall: (entry: MarketEntry) => void;
}) {
  const { t, locale } = useI18n();
  const [busy, setBusy] = useState(false);
  const [confirmRollback, setConfirmRollback] = useState(false);
  const detail = usePluginQuery(pluginId);

  const run = async (action: () => Promise<unknown>, successKey: TranslationKey) => {
    setBusy(true);
    try {
      await action();
      toast(t(successKey));
      onChanged();
      void detail.refetch();
    } catch (cause) {
      reportFailure(t, cause);
    } finally {
      setBusy(false);
    }
  };

  const manifest = detail.data?.manifest;
  const permissions = detail.data?.permissions.network ?? [];
  const endpointFields = detail.data?.permissions.endpointFields;
  const versions = detail.data?.installedVersions ?? [];
  // Waiting for the version keeps the URL identical to the one the row already
  // loaded, so opening the dialog reuses the cached image instead of refetching.
  const iconSrc = detail.data && pluginId ? api.pluginIconURL(pluginId, detail.data.version) : entry?.iconUrl;
  // One resolution for the whole dialog, from whichever copy of the labels is in
  // hand: the manifest once the detail arrives, the index entry until then.
  const source = manifest ?? entry;
  const localized = useMemo(() => (source ? localizeDocument(source, locale) : undefined), [source, locale]);
  const name = localized?.name ?? pluginId ?? entry?.id;
  const description = localized?.description;
  // A market entry that is not installed has no pluginId yet, but the index
  // row knows its id — the panel shows that instead of a blank ID line.
  const idValue = pluginId ?? entry?.id;
  const homepage = manifest?.homepage ?? entry?.homepage;
  const homepageLabel = homepage?.replace(/^https?:\/\//, "").replace(/\/$/, "");

  return (
    <>
      {/* The parent only mounts this dialog once something is selected, and a market entry that is not installed yet has no pluginId to compare against. */}
      <Dialog open onOpenChange={(open) => !open && onClose()}>
        <DialogContent className="grid-rows-[auto_minmax(0,1fr)_auto] max-h-[90dvh] [overscroll-behavior:contain] sm:max-w-lg">
          <DialogHeader>
            <div className="flex items-center gap-3 pr-9">
              <PluginIcon kind={detail.data?.kind ?? entry?.kind ?? ""} src={iconSrc} size="lg" />
              <DialogTitle className="min-w-0 [overflow-wrap:anywhere]">{name}</DialogTitle>
            </div>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          <div className="flex min-h-0 flex-col gap-4 overflow-y-auto text-xs [scrollbar-gutter:stable]">
            {detail.error ? <ErrorBlock error={detail.error} onRetry={() => void detail.refetch()} /> : null}
            <dl className="divide-y divide-border/60 rounded-lg border border-border/70 bg-muted/40">
              <MetaRow label={t("plugins.id")}>
                <span className="font-mono">{idValue}</span>
              </MetaRow>
              <MetaRow label={t("plugins.version")}>
                <span className="num font-mono">{detail.data?.version ?? entry?.version}</span>
              </MetaRow>
              <MetaRow label={t("plugins.kind")}>{pluginKindLabel(t, detail.data?.kind ?? entry?.kind ?? "")}</MetaRow>
              <MetaRow label={t("plugins.author")}>{manifest?.author ?? entry?.author ?? t("state.unknown")}</MetaRow>
              <MetaRow label={t("plugins.source")}>
                <SourceBadge source={detail.data?.source ?? entry?.source ?? "community"} />
              </MetaRow>
              <MetaRow label={t("plugins.hostApiVersion")}>
                <span className="font-mono">{manifest?.hostApiVersion ?? entry?.hostApiVersion}</span>
              </MetaRow>
              {entry ? (
                <MetaRow label={t("plugins.npmPackage")}>
                  <span className="font-mono">{entry.npmPackage}</span>
                </MetaRow>
              ) : null}
              {homepage ? (
                <MetaRow label={t("plugins.homepage")}>
                  <a
                    className="inline-flex max-w-full items-start gap-1 font-mono text-[11px] font-normal text-primary hover:underline"
                    href={homepage}
                    target="_blank"
                    rel="noreferrer"
                  >
                    <span className="min-w-0 line-clamp-2 [overflow-wrap:anywhere]">{homepageLabel}</span>
                    <ExternalLink className="mt-0.5 size-3 shrink-0" />
                  </a>
                </MetaRow>
              ) : null}
            </dl>

            {detail.data?.lastError ? (
              <p className="rounded-lg bg-down-soft px-3 py-2 text-down [overflow-wrap:anywhere]">
                <span className="font-medium">{t("plugins.lastError")}:</span> {detail.data.lastError}
              </p>
            ) : null}

            {entry && !detail.data ? <EntryPermissions entry={entry} /> : null}

            {detail.data ? (
              <div className="space-y-1.5">
                <h4 className="text-[13px] font-medium">{t("plugins.permissions")}</h4>
                {permissions.length > 0 || !endpointFields ? <PermissionList permissions={permissions} /> : null}
                {endpointFields ? (
                  <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
                    {t("plugins.tcpEndpointFromConfig")}{" "}
                    <code className="rounded bg-muted px-1 py-0.5 font-mono text-[11px]">{endpointFields.host}</code>:
                    <code className="rounded bg-muted px-1 py-0.5 font-mono text-[11px]">{endpointFields.port}</code>
                  </p>
                ) : null}
              </div>
            ) : null}

            {versions.length > 0 ? (
              <div className="space-y-1.5">
                <h4 className="text-[13px] font-medium">{t("plugins.versions")}</h4>
                <ul className="flex flex-wrap gap-1">
                  {versions.map((version) => (
                    <li
                      key={version}
                      className={cn(
                        "num rounded-md px-2 py-0.5 font-mono text-[11px]",
                        version === detail.data?.version
                          ? "bg-primary font-medium text-primary-foreground"
                          : "bg-muted text-foreground/80",
                      )}
                    >
                      {version}
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
          </div>
          {/* Mobile: one control row (enable cluster left, rollback right)
              with the rollback hint as a caption underneath, then the
              actions. On wide screens both wrappers dissolve (sm:contents)
              into the footer's single row: rollback left, enable and
              actions right, hint under the rollback button. */}
          <DialogFooter className="flex-col gap-3 sm:flex-row sm:items-center">
            {detail.data ? (
              <div className="flex flex-col gap-1.5 sm:contents">
                <div className="flex items-center justify-between gap-2 sm:contents">
                  <div className="flex items-center gap-2 sm:order-2">
                    <span className="text-xs text-muted-foreground">{t("plugins.enable")}</span>
                    <Switch
                      checked={detail.data.enabled}
                      disabled={busy}
                      aria-label={`${t("plugins.enable")}: ${pluginId ?? ""}`}
                      onCheckedChange={(checked) =>
                        void run(
                          () => api.setPluginEnabled(pluginId ?? "", checked),
                          checked ? "plugins.enabled" : "plugins.disabled",
                        )
                      }
                    />
                  </div>
                  <div className="sm:order-1 sm:mr-auto">
                    <Button
                      variant="ghost"
                      className="max-sm:-mr-2"
                      disabled={busy || versions.length < 2}
                      onClick={() => setConfirmRollback(true)}
                    >
                      {busy ? <LoaderCircle className="animate-spin" /> : <RotateCcw />}
                      {t("action.rollback")}
                    </Button>
                    {versions.length < 2 ? (
                      <span className="mt-1 hidden text-[11px] text-muted-foreground sm:block">
                        {t("plugins.rollbackUnavailable")}
                      </span>
                    ) : null}
                  </div>
                </div>
                {versions.length < 2 ? (
                  <span className="text-[11px] text-muted-foreground sm:hidden">
                    {t("plugins.rollbackUnavailable")}
                  </span>
                ) : null}
              </div>
            ) : null}
            <div className="flex gap-2 sm:contents">
              <Button variant="outline" className="flex-1 sm:order-4 sm:flex-none" onClick={onClose}>
                {t("action.close")}
              </Button>
              {!detail.data && entry && !entry.installedVersion ? (
                <Button className="flex-1 sm:order-3 sm:flex-none" onClick={() => onInstall(entry)}>
                  <Download />
                  {t("action.install")}
                </Button>
              ) : null}
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <ConfirmActionDialog
        open={confirmRollback}
        onCancel={() => setConfirmRollback(false)}
        title={t("action.rollback")}
        description={t("plugins.rollbackQuestion")}
        confirmLabel={t("action.rollback")}
        busy={busy}
        onConfirm={() => {
          setConfirmRollback(false);
          void run(() => api.rollbackPlugin(pluginId ?? ""), "plugins.rolledBack");
        }}
      />
    </>
  );
}

export function PluginsPage() {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const installed = usePluginsQuery();
  const market = useMarketQuery();
  const [search, setSearch] = useState("");
  const [kind, setKind] = useState(ALL_KINDS);
  const [detailId, setDetailId] = useState<string | null>(null);
  const [detailEntry, setDetailEntry] = useState<MarketEntry | null>(null);
  const [installing, setInstalling] = useState<MarketEntry | null>(null);
  const [uninstalling, setUninstalling] = useState<PluginInfo | null>(null);
  const [upgrading, setUpgrading] = useState<MarketEntry | null>(null);
  const [tab, setTab] = useState("installed");
  const [busyKey, setBusyKey] = useState<string | null>(null);

  // A row shows the reader's language and stays findable under the English the
  // index was written in.
  const entries = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return (market.data?.plugins ?? [])
      .map((entry) => {
        const localized = pickLocalized(entry.i18n, locale);
        return { entry, name: localized.name ?? entry.name, description: localized.description ?? entry.description };
      })
      .filter(({ entry, name, description }) => {
        if (kind !== ALL_KINDS && entry.kind !== kind) return false;
        if (needle === "") return true;
        return `${name} ${entry.name} ${entry.id} ${description} ${entry.author}`.toLowerCase().includes(needle);
      });
  }, [market.data, search, kind, locale]);

  const entryName = (entry: MarketEntry | null) =>
    entry ? (pickLocalized(entry.i18n, locale).name ?? entry.name) : "";

  // The installed list leads with the manifest's readable name (localized
  // when the plugin carries a translation) and demotes the id to secondary
  // text, as the pickers do; the id stands in alone only when the manifest
  // could not be read and left no name behind.
  const pluginName = (plugin: PluginInfo) => pickLocalized(plugin.i18n, locale).name ?? plugin.name ?? plugin.id;

  const refreshAll = () => {
    void installed.refetch();
    void market.refetch();
  };

  const install = async (entry: MarketEntry) => {
    setBusyKey(`install:${entry.id}`);
    try {
      const result = await api.installPlugin(entry.id);
      toast(t("plugins.installedDone"), {
        description: t("plugins.grantedPermissions", {
          permissions: result.permissions.length > 0 ? result.permissions.join(", ") : t("plugins.noPermissions"),
        }),
      });
      setInstalling(null);
      void invalidatePluginQueries(queryClient, entry.id);
    } catch (cause) {
      reportFailure(t, cause);
    } finally {
      setBusyKey(null);
    }
  };

  const upgrade = async (entry: MarketEntry) => {
    setBusyKey(`upgrade:${entry.id}`);
    try {
      const result = await api.upgradePlugin(entry.id);
      setUpgrading(null);
      toast(t("plugins.upgraded"), {
        description:
          result.permissions && result.permissions.length > 0
            ? t("plugins.upgradedPermissions", { permissions: result.permissions.join(", ") })
            : undefined,
      });
      void invalidatePluginQueries(queryClient, entry.id);
    } catch (cause) {
      reportFailure(t, cause);
    } finally {
      setBusyKey(null);
    }
  };

  const uninstall = async (plugin: PluginInfo) => {
    setBusyKey(`uninstall:${plugin.id}`);
    try {
      await api.uninstallPlugin(plugin.id);
      toast(t("plugins.uninstalled"));
      setUninstalling(null);
      void invalidatePluginQueries(queryClient, plugin.id);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusyKey(null);
    }
  };

  const toggleEnabled = async (plugin: PluginInfo, enabled: boolean) => {
    setBusyKey(`toggle:${plugin.id}`);
    try {
      await api.setPluginEnabled(plugin.id, enabled);
      toast(enabled ? t("plugins.enabled") : t("plugins.disabled"));
      void invalidatePluginQueries(queryClient, plugin.id);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusyKey(null);
    }
  };

  const plugins = installed.data ?? [];

  return (
    <>
      <PageHeader
        title={t("plugins.title")}
        description={t("plugins.subtitle")}
        actions={<RefreshButton onRefresh={refreshAll} busy={installed.isFetching || market.isFetching} />}
      />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="installed">{t("plugins.installed")}</TabsTrigger>
          <TabsTrigger value="market">{t("plugins.market")}</TabsTrigger>
        </TabsList>

        <TabsContent value="installed" className="mt-3 space-y-3">
          {installed.error ? <ErrorBlock error={installed.error} onRetry={() => void installed.refetch()} /> : null}
          {installed.isPending ? <LoadingBlock rows={3} /> : null}
          {installed.data ? (
            plugins.length === 0 ? (
              <EmptyBlock
                message={t("plugins.noInstalled")}
                action={
                  <Button size="sm" variant="outline" onClick={() => setTab("market")}>
                    <Download />
                    {t("plugins.gotoMarket")}
                  </Button>
                }
              />
            ) : (
              <>
                <Panel className="py-0 sm:hidden">
                  <ul className="divide-y divide-border/60">
                    {plugins.map((plugin) => (
                      <li key={plugin.id} className="flex flex-col gap-1.5 px-4 py-3">
                        <div className="flex items-center gap-2.5">
                          <PluginIcon size="sm" kind={plugin.kind} src={api.pluginIconURL(plugin.id, plugin.version)} />
                          <button
                            type="button"
                            className="min-w-0 flex-1 cursor-pointer truncate text-left font-medium hover:underline"
                            onClick={() => {
                              setDetailEntry(null);
                              setDetailId(plugin.id);
                            }}
                          >
                            {pluginName(plugin)}
                          </button>
                          <span className="num shrink-0 font-mono text-xs text-muted-foreground">{plugin.version}</span>
                          <Switch
                            checked={plugin.enabled}
                            disabled={busyKey !== null}
                            aria-label={`${t("plugins.enable")}: ${plugin.id}`}
                            onCheckedChange={(checked) => void toggleEnabled(plugin, checked)}
                          />
                        </div>
                        {pluginName(plugin) !== plugin.id ? (
                          <span className="truncate pl-[2.375rem] font-mono text-[11px] text-muted-foreground">
                            {plugin.id}
                          </span>
                        ) : null}
                        <div className="flex items-center gap-2 pl-[2.375rem] text-xs text-muted-foreground">
                          <span className="inline-flex shrink-0 items-center gap-1.5">
                            <PluginKindIcon kind={plugin.kind} />
                            {pluginKindLabel(t, plugin.kind)}
                          </span>
                          <SourceBadge source={plugin.source} />
                          {plugin.failureCount > 0 ? (
                            <span className="num shrink-0 text-down">
                              {t("plugins.failureCount")} {plugin.failureCount}
                            </span>
                          ) : null}
                          <span className="flex-1" />
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => {
                              setDetailEntry(null);
                              setDetailId(plugin.id);
                            }}
                          >
                            {t("action.details")}
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            className={DANGER_ACTION}
                            aria-label={t("action.uninstall")}
                            onClick={() => setUninstalling(plugin)}
                          >
                            <Trash2 />
                          </Button>
                        </div>
                        {plugin.lastError ? (
                          <span className="truncate pl-[2.375rem] text-xs text-down">{plugin.lastError}</span>
                        ) : null}
                      </li>
                    ))}
                  </ul>
                </Panel>
                <Panel className="hidden py-0 sm:block">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t("plugins.name")}</TableHead>
                        <TableHead>{t("plugins.kind")}</TableHead>
                        <TableHead>{t("plugins.version")}</TableHead>
                        <TableHead>{t("plugins.source")}</TableHead>
                        <TableHead className="text-right">{t("plugins.failureCount")}</TableHead>
                        <TableHead>{t("plugins.enable")}</TableHead>
                        <TableHead className="text-right" />
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {plugins.map((plugin) => (
                        <TableRow key={plugin.id}>
                          <TableCell>
                            <div className="flex items-center gap-2">
                              <PluginIcon
                                size="sm"
                                kind={plugin.kind}
                                src={api.pluginIconURL(plugin.id, plugin.version)}
                              />
                              <button
                                type="button"
                                className="min-w-0 cursor-pointer truncate text-left font-medium hover:underline"
                                onClick={() => {
                                  setDetailEntry(null);
                                  setDetailId(plugin.id);
                                }}
                              >
                                {pluginName(plugin)}
                              </button>
                              {pluginName(plugin) !== plugin.id ? (
                                <span className="shrink-0 font-mono text-[11px] text-muted-foreground">
                                  {plugin.id}
                                </span>
                              ) : null}
                            </div>
                            {plugin.lastError ? (
                              <span className="block max-w-64 truncate text-xs text-down">{plugin.lastError}</span>
                            ) : null}
                          </TableCell>
                          <TableCell className="text-xs">
                            <span className="inline-flex items-center gap-1.5">
                              <PluginKindIcon kind={plugin.kind} />
                              {pluginKindLabel(t, plugin.kind)}
                            </span>
                          </TableCell>
                          <TableCell className="num font-mono text-xs">{plugin.version}</TableCell>
                          <TableCell>
                            <SourceBadge source={plugin.source} />
                          </TableCell>
                          <TableCell className="num text-right text-xs">{plugin.failureCount}</TableCell>
                          <TableCell>
                            <Switch
                              checked={plugin.enabled}
                              disabled={busyKey !== null}
                              aria-label={`${t("plugins.enable")}: ${plugin.id}`}
                              onCheckedChange={(checked) => void toggleEnabled(plugin, checked)}
                            />
                          </TableCell>
                          <TableCell className="text-right">
                            <div className="inline-flex items-center gap-1">
                              <Button
                                variant="ghost"
                                size="sm"
                                onClick={() => {
                                  setDetailEntry(null);
                                  setDetailId(plugin.id);
                                }}
                              >
                                {t("action.details")}
                              </Button>
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                className={DANGER_ACTION}
                                aria-label={t("action.uninstall")}
                                onClick={() => setUninstalling(plugin)}
                              >
                                <Trash2 />
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </Panel>
              </>
            )
          ) : null}
        </TabsContent>

        <TabsContent value="market" className="mt-3 space-y-3">
          <div className="flex flex-wrap items-end gap-2">
            <Field className="min-w-56 flex-1">
              <FieldLabel htmlFor="plugin-market-search">{t("plugins.marketSearchLabel")}</FieldLabel>
              <div className="relative">
                <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  id="plugin-market-search"
                  className="pl-8"
                  placeholder={t("plugins.searchPlaceholder")}
                  value={search}
                  onChange={(event) => setSearch(event.target.value)}
                />
                {search ? (
                  <button
                    type="button"
                    onClick={() => setSearch("")}
                    aria-label={t("plugins.clearSearch")}
                    className="absolute top-1/2 right-1.5 flex size-6 -translate-y-1/2 items-center justify-center rounded-full text-muted-foreground hover:bg-muted hover:text-foreground"
                  >
                    <X className="size-3.5" />
                  </button>
                ) : null}
              </div>
            </Field>
            <Field className="w-48">
              <FieldLabel htmlFor="plugin-kind-filter">{t("plugins.kindFilterLabel")}</FieldLabel>
              <Select value={kind} onValueChange={(value) => value && setKind(value)}>
                <SelectTrigger id="plugin-kind-filter" className="w-40" aria-label={t("plugins.allKinds")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL_KINDS}>{t("plugins.allKinds")}</SelectItem>
                  {PLUGIN_KINDS.map((option) => (
                    <SelectItem key={option} value={option}>
                      <span className="flex items-center gap-2">
                        <PluginKindIcon kind={option} />
                        {pluginKindLabel(t, option)}
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          </div>

          {market.error ? <MarketError error={market.error} onRetry={() => void market.refetch()} /> : null}
          {market.isPending ? <LoadingBlock rows={4} /> : null}
          {!market.error && market.data ? (
            entries.length === 0 ? (
              <EmptyBlock
                message={t("plugins.noMarket")}
                action={
                  search || kind !== ALL_KINDS ? (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        setSearch("");
                        setKind(ALL_KINDS);
                      }}
                    >
                      {t("plugins.clearSearch")}
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <>
                <Panel className="py-0 sm:hidden">
                  <ul className="divide-y divide-border/60">
                    {entries.map(({ entry, name, description }) => (
                      <li key={entry.id} className="flex flex-col gap-1 px-4 py-3">
                        <div className="flex items-center gap-2.5">
                          <PluginIcon size="sm" kind={entry.kind} src={entry.iconUrl} />
                          <button
                            type="button"
                            className="min-w-0 flex-1 cursor-pointer truncate text-left font-medium hover:underline"
                            onClick={() => {
                              setDetailEntry(entry);
                              setDetailId(entry.installedVersion ? entry.id : null);
                            }}
                          >
                            {name}
                          </button>
                          {entry.updateAvailable ? (
                            <Button
                              variant="outline"
                              size="sm"
                              disabled={busyKey !== null}
                              onClick={() => setUpgrading(entry)}
                            >
                              <BusyLabel busy={busyKey === `upgrade:${entry.id}`} busyText={t("plugins.upgrading")}>
                                <Download />
                                {t("action.upgrade")}
                              </BusyLabel>
                            </Button>
                          ) : entry.installedVersion ? (
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() => {
                                setDetailEntry(entry);
                                setDetailId(entry.id);
                              }}
                            >
                              {t("action.details")}
                            </Button>
                          ) : (
                            <Button size="sm" disabled={busyKey !== null} onClick={() => setInstalling(entry)}>
                              <BusyLabel busy={busyKey === `install:${entry.id}`} busyText={t("plugins.installing")}>
                                <Download />
                                {t("action.install")}
                              </BusyLabel>
                            </Button>
                          )}
                        </div>
                        <p className="truncate pl-[2.375rem] text-xs text-muted-foreground">{description}</p>
                        <p className="flex flex-wrap items-center gap-x-2 gap-y-1 pl-[2.375rem] text-[11px] text-muted-foreground">
                          <span className="inline-flex items-center gap-1.5">
                            <PluginKindIcon kind={entry.kind} />
                            {pluginKindLabel(t, entry.kind)}
                          </span>
                          <SourceBadge source={entry.source} />
                          <span>{entry.author}</span>
                          <span className="num font-mono">{entry.version}</span>
                          {entry.installedVersion ? (
                            <span>
                              {t("plugins.installedVersion")}: {entry.installedVersion}
                            </span>
                          ) : null}
                          {entry.updateAvailable ? (
                            <span className="inline-flex rounded-full bg-degraded-soft px-2 py-0.5 font-medium text-degraded ring-1 ring-inset ring-degraded/30">
                              {t("plugins.updateAvailable")}
                            </span>
                          ) : null}
                          {entry.unverified ? (
                            <span
                              title={t("plugins.unverifiedHint")}
                              className="inline-flex rounded-full bg-muted px-2 py-0.5 font-medium ring-1 ring-inset ring-border"
                            >
                              {t("plugins.unverified")}
                            </span>
                          ) : null}
                        </p>
                      </li>
                    ))}
                  </ul>
                </Panel>
                <Panel className="hidden py-0 sm:block">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t("plugins.name")}</TableHead>
                        <TableHead>{t("plugins.kind")}</TableHead>
                        <TableHead>{t("plugins.author")}</TableHead>
                        <TableHead>{t("plugins.version")}</TableHead>
                        <TableHead className="text-right" />
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {entries.map(({ entry, name, description }) => (
                        <TableRow key={entry.id}>
                          <TableCell className="max-w-80">
                            <div className="flex items-center gap-2">
                              <PluginIcon size="sm" kind={entry.kind} src={entry.iconUrl} />
                              <button
                                type="button"
                                className="cursor-pointer text-left font-medium hover:underline"
                                onClick={() => {
                                  setDetailEntry(entry);
                                  setDetailId(entry.installedVersion ? entry.id : null);
                                }}
                              >
                                {name}
                              </button>
                            </div>
                            <span className="block truncate text-xs text-muted-foreground">{description}</span>
                          </TableCell>
                          <TableCell className="text-xs">
                            <span className="inline-flex items-center gap-1.5">
                              <PluginKindIcon kind={entry.kind} />
                              {pluginKindLabel(t, entry.kind)}
                            </span>
                          </TableCell>
                          <TableCell className="text-xs">
                            <div className="flex items-center gap-1.5">
                              <SourceBadge source={entry.source} />
                              <span>{entry.author}</span>
                            </div>
                          </TableCell>
                          <TableCell className="num font-mono text-xs">
                            {entry.version}
                            {entry.installedVersion ? (
                              <span className="block text-muted-foreground">
                                {t("plugins.installedVersion")}: {entry.installedVersion}
                              </span>
                            ) : null}
                            {entry.updateAvailable ? (
                              <span className="mt-1 inline-flex rounded-full bg-degraded-soft px-2 py-0.5 text-xs font-medium text-degraded ring-1 ring-inset ring-degraded/30">
                                {t("plugins.updateAvailable")}
                              </span>
                            ) : null}
                            {entry.unverified ? (
                              <span
                                title={t("plugins.unverifiedHint")}
                                className="mt-1 inline-flex rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground ring-1 ring-inset ring-border"
                              >
                                {t("plugins.unverified")}
                              </span>
                            ) : null}
                          </TableCell>
                          <TableCell className="text-right">
                            <div className="inline-flex items-center gap-1">
                              <Button
                                variant="ghost"
                                size="sm"
                                onClick={() => {
                                  setDetailEntry(entry);
                                  setDetailId(entry.installedVersion ? entry.id : null);
                                }}
                              >
                                {t("action.details")}
                              </Button>
                              {entry.updateAvailable ? (
                                <Button
                                  variant="outline"
                                  size="sm"
                                  disabled={busyKey !== null}
                                  onClick={() => setUpgrading(entry)}
                                >
                                  <BusyLabel busy={busyKey === `upgrade:${entry.id}`} busyText={t("plugins.upgrading")}>
                                    <Download />
                                    {t("action.upgrade")}
                                  </BusyLabel>
                                </Button>
                              ) : entry.installedVersion ? null : (
                                <Button size="sm" disabled={busyKey !== null} onClick={() => setInstalling(entry)}>
                                  <BusyLabel
                                    busy={busyKey === `install:${entry.id}`}
                                    busyText={t("plugins.installing")}
                                  >
                                    <Download />
                                    {t("action.install")}
                                  </BusyLabel>
                                </Button>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </Panel>
              </>
            )
          ) : null}
        </TabsContent>
      </Tabs>

      {detailId !== null || detailEntry !== null ? (
        <DetailDialog
          pluginId={detailId}
          entry={detailEntry}
          onClose={() => {
            setDetailId(null);
            setDetailEntry(null);
          }}
          onChanged={() => void invalidatePluginQueries(queryClient)}
          onInstall={(entry) => {
            setDetailId(null);
            setDetailEntry(null);
            setInstalling(entry);
          }}
        />
      ) : null}

      <ConfirmActionDialog
        open={installing !== null}
        onCancel={() => setInstalling(null)}
        title={t("plugins.installTitle")}
        description={t("plugins.installConfirm", { name: entryName(installing), version: installing?.version ?? "" })}
        confirmLabel={t("action.install")}
        busy={busyKey !== null}
        busyLabel={t("plugins.installing")}
        onConfirm={() => installing && void install(installing)}
      >
        {installing ? <EntryPermissions entry={installing} /> : null}
      </ConfirmActionDialog>

      <ConfirmActionDialog
        open={upgrading !== null}
        onCancel={() => setUpgrading(null)}
        title={t("action.upgrade")}
        description={t("plugins.upgradeConfirm", { name: entryName(upgrading), version: upgrading?.version ?? "" })}
        confirmLabel={t("action.upgrade")}
        busy={busyKey !== null}
        busyLabel={t("plugins.upgrading")}
        onConfirm={() => upgrading && void upgrade(upgrading)}
      >
        {upgrading ? <EntryPermissions entry={upgrading} /> : null}
      </ConfirmActionDialog>

      <ConfirmActionDialog
        open={uninstalling !== null}
        onCancel={() => setUninstalling(null)}
        title={t("plugins.uninstallTitle")}
        description={t("plugins.uninstallConfirm", {
          name: uninstalling ? pluginName(uninstalling) : "",
        })}
        confirmLabel={t("action.uninstall")}
        destructive
        busy={busyKey !== null}
        busyLabel={t("plugins.uninstalling")}
        onConfirm={() => uninstalling && void uninstall(uninstalling)}
      />
    </>
  );
}
