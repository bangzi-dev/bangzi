import { Download, ExternalLink, LoaderCircle, RotateCcw, Search, Trash2, X } from "lucide-react";
import { useMemo, useState } from "react";
import { Chip } from "@/components/chip";
import { MarketError } from "@/components/market-error";
import { PluginIcon } from "@/components/plugin-icon";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { Panel } from "@/components/panel";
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
import { errorMessage } from "@/lib/utils";
import { pluginKindLabel } from "@/lib/kind-label";
import { PluginKindIcon } from "@/components/kind-icon";
import { toast } from "sonner";
import { DANGER_ACTION } from "@/lib/styles";

const KINDS = ["notifier", "check", "theme"] as const;
const ALL_KINDS = "all";

type Translate = (key: TranslationKey, params?: Record<string, string | number>) => string;

// A market failure carries the addresses the server tried, which is noise in a
// toast; the grouped sentence says what to do next instead. Anything without
// that classification — a rejected manifest, a disabled toggle — keeps its own
// message.
function reportFailure(t: Translate, cause: unknown) {
  const failure = classifyMarketError(cause);
  if (failure.attempts.length === 0) {
    toast.error(errorMessage(cause));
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
        <li key={permission} className="rounded-sm border border-border px-1.5 py-0.5 font-mono text-xs">
          {permission}
        </li>
      ))}
    </ul>
  );
}

// What the index itself declares this entry will ask for. The manifest stays
// authoritative, so when the index declares nothing the dialog says so
// instead of presenting an empty list as "no permissions".
function EntryPermissions({ entry }: { entry: MarketEntry }) {
  const { t } = useI18n();
  return (
    <div className="space-y-1.5">
      <h4 className="text-xs font-medium">{t("plugins.permissionsTitle")}</h4>
      {entry.permissions && entry.permissions.length > 0 ? (
        <PermissionList permissions={entry.permissions} />
      ) : (
        <p className="text-xs text-muted-foreground">{t("plugins.permissionsUnknown")}</p>
      )}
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
  const name = localized?.name ?? pluginId;
  const description = localized?.description;

  return (
    <>
      {/* The parent only mounts this dialog once something is selected, and a market entry that is not installed yet has no pluginId to compare against. */}
      <Dialog open onOpenChange={(open) => !open && onClose()}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <div className="flex items-center gap-3">
              <PluginIcon kind={detail.data?.kind ?? entry?.kind ?? ""} src={iconSrc} size="lg" />
              <DialogTitle>{name}</DialogTitle>
            </div>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-3 overflow-y-auto px-4 py-3 text-xs">
            {detail.error ? <ErrorBlock error={detail.error} onRetry={() => void detail.refetch()} /> : null}
            <div className="grid grid-cols-2 gap-2">
              <span className="text-muted-foreground">{t("plugins.id")}</span>
              <span className="font-mono">{pluginId}</span>
              <span className="text-muted-foreground">{t("plugins.version")}</span>
              <span className="num font-mono">{detail.data?.version ?? entry?.version}</span>
              <span className="text-muted-foreground">{t("plugins.kind")}</span>
              <span>{pluginKindLabel(t, detail.data?.kind ?? entry?.kind ?? "")}</span>
              <span className="text-muted-foreground">{t("plugins.author")}</span>
              <span>{manifest?.author ?? entry?.author ?? t("state.unknown")}</span>
              <span className="text-muted-foreground">{t("plugins.source")}</span>
              <span>
                <SourceBadge source={detail.data?.source ?? entry?.source ?? "community"} />
              </span>
              <span className="text-muted-foreground">{t("plugins.hostApiVersion")}</span>
              <span className="font-mono">{manifest?.hostApiVersion ?? entry?.hostApiVersion}</span>
              {entry ? (
                <>
                  <span className="text-muted-foreground">{t("plugins.npmPackage")}</span>
                  <span className="font-mono">{entry.npmPackage}</span>
                </>
              ) : null}
              {detail.data?.lastError ? (
                <>
                  <span className="text-muted-foreground">{t("plugins.lastError")}</span>
                  <span className="text-down">{detail.data.lastError}</span>
                </>
              ) : null}
            </div>

            {(manifest?.homepage ?? entry?.homepage) ? (
              <a
                className="inline-flex items-center gap-1 text-primary hover:underline"
                href={manifest?.homepage ?? entry?.homepage}
                target="_blank"
                rel="noreferrer"
              >
                {t("plugins.homepage")}
                <ExternalLink className="size-3" />
              </a>
            ) : null}

            {entry && !detail.data ? <EntryPermissions entry={entry} /> : null}

            {detail.data ? (
              <div className="space-y-1.5">
                <h4 className="font-medium">{t("plugins.permissions")}</h4>
                {permissions.length > 0 || !endpointFields ? <PermissionList permissions={permissions} /> : null}
                {endpointFields ? (
                  <p className="text-xs text-muted-foreground">
                    {t("plugins.tcpEndpointFromConfig")} <code>{endpointFields.host}</code>:
                    <code>{endpointFields.port}</code>
                  </p>
                ) : null}
              </div>
            ) : null}

            {versions.length > 0 ? (
              <div className="space-y-1.5">
                <h4 className="font-medium">{t("plugins.versions")}</h4>
                <p className="num font-mono text-muted-foreground">{versions.join(", ")}</p>
              </div>
            ) : null}
          </div>
          <DialogFooter>
            {detail.data ? (
              <>
                <div className="mr-auto flex flex-col gap-1">
                  <Button
                    variant="ghost"
                    disabled={busy || versions.length < 2}
                    onClick={() => setConfirmRollback(true)}
                  >
                    {busy ? <LoaderCircle className="animate-spin" /> : <RotateCcw />}
                    {t("action.rollback")}
                  </Button>
                  {versions.length < 2 ? (
                    <span className="text-[11px] text-muted-foreground">{t("plugins.rollbackUnavailable")}</span>
                  ) : null}
                </div>
                <div className="flex items-center gap-2">
                  <span className="text-xs text-muted-foreground">{t("plugins.enable")}</span>
                  <Switch
                    checked={detail.data.enabled}
                    disabled={busy}
                    onCheckedChange={(checked) =>
                      void run(
                        () => api.setPluginEnabled(pluginId ?? "", checked),
                        checked ? "plugins.enabled" : "plugins.disabled",
                      )
                    }
                  />
                </div>
              </>
            ) : null}
            {!detail.data && entry && !entry.installedVersion ? (
              <Button onClick={() => onInstall(entry)}>
                <Download />
                {t("action.install")}
              </Button>
            ) : null}
            <Button variant="outline" onClick={onClose}>
              {t("action.close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <AlertDialog open={confirmRollback} onOpenChange={(open) => !open && setConfirmRollback(false)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("action.rollback")}</AlertDialogTitle>
            <AlertDialogDescription>{t("plugins.rollbackQuestion")}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction
              disabled={busy}
              onClick={() => {
                setConfirmRollback(false);
                void run(() => api.rollbackPlugin(pluginId ?? ""), "plugins.rolledBack");
              }}
            >
              {t("action.rollback")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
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
      toast.error(errorMessage(cause));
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
      toast.error(errorMessage(cause));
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
              <Panel className="py-0">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("plugins.id")}</TableHead>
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
                              className="cursor-pointer font-mono text-xs hover:underline"
                              onClick={() => {
                                setDetailEntry(null);
                                setDetailId(plugin.id);
                              }}
                            >
                              {plugin.id}
                            </button>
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
                  {KINDS.map((option) => (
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
              <Panel className="py-0">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("plugins.id")}</TableHead>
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
                                <Download />
                                {busyKey === `upgrade:${entry.id}` ? (
                                  <>
                                    <LoaderCircle className="animate-spin" />
                                    {t("plugins.upgrading")}
                                  </>
                                ) : (
                                  t("action.upgrade")
                                )}
                              </Button>
                            ) : entry.installedVersion ? null : (
                              <Button size="sm" disabled={busyKey !== null} onClick={() => setInstalling(entry)}>
                                {busyKey === `install:${entry.id}` ? (
                                  <>
                                    <LoaderCircle className="animate-spin" />
                                    {t("plugins.installing")}
                                  </>
                                ) : (
                                  <>
                                    <Download />
                                    {t("action.install")}
                                  </>
                                )}
                              </Button>
                            )}
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </Panel>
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

      <AlertDialog open={installing !== null} onOpenChange={(open) => !open && setInstalling(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("plugins.installTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("plugins.installConfirm", { name: entryName(installing), version: installing?.version ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {installing ? <EntryPermissions entry={installing} /> : null}
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction disabled={busyKey !== null} onClick={() => installing && void install(installing)}>
              {installing && busyKey === `install:${installing.id}` ? (
                <>
                  <LoaderCircle className="animate-spin" />
                  {t("plugins.installing")}
                </>
              ) : (
                t("action.install")
              )}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={upgrading !== null} onOpenChange={(open) => !open && setUpgrading(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("action.upgrade")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("plugins.upgradeConfirm", { name: entryName(upgrading), version: upgrading?.version ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {upgrading ? <EntryPermissions entry={upgrading} /> : null}
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction disabled={busyKey !== null} onClick={() => upgrading && void upgrade(upgrading)}>
              {upgrading && busyKey === `upgrade:${upgrading.id}` ? (
                <>
                  <LoaderCircle className="animate-spin" />
                  {t("plugins.upgrading")}
                </>
              ) : (
                t("action.upgrade")
              )}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={uninstalling !== null} onOpenChange={(open) => !open && setUninstalling(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("plugins.uninstallTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("plugins.uninstallConfirm", { name: uninstalling?.id ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={busyKey !== null}
              onClick={() => uninstalling && void uninstall(uninstalling)}
            >
              {uninstalling && busyKey === `uninstall:${uninstalling.id}` ? (
                <>
                  <LoaderCircle className="animate-spin" />
                  {t("plugins.uninstalling")}
                </>
              ) : (
                t("action.uninstall")
              )}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
