import { Globe, History, Pencil, Plus, Puzzle, Send, Trash2 } from "lucide-react";
import { useState } from "react";
import { ChannelForm } from "@/components/channel-form";
import { Chip } from "@/components/chip";
import { Panel } from "@/components/panel";
import { PluginIcon } from "@/components/plugin-icon";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { Button } from "@/components/ui/button";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import { Switch } from "@/components/ui/switch";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { Channel } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { invalidateChannelQueries, useChannelDeliveriesQuery, useChannelsQuery } from "@/lib/queries/channels";
import { usePluginsQuery } from "@/lib/queries/plugins";
import { pickLocalized } from "@/lib/plugin-i18n";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";
import { toast } from "sonner";
import { DANGER_ACTION, ROW_ACTION } from "@/lib/styles";

export function ChannelsPage() {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const { data, error, isPending, isFetching, refetch } = useChannelsQuery();
  const installedPlugins = usePluginsQuery();
  const pluginById = new Map((installedPlugins.data ?? []).map((plugin) => [plugin.id, plugin]));
  // The readable plugin name leads the name cell's subtext under the plugin
  // avatar; the id stays as secondary text there, and stands in alone until
  // the plugin list arrives or the plugin is gone.
  const pluginName = (pluginId: string) => {
    const plugin = pluginById.get(pluginId);
    return pickLocalized(plugin?.i18n, locale).name ?? plugin?.name ?? pluginId;
  };
  const pluginOf = (channel: Channel) => (channel.pluginId ? pluginById.get(channel.pluginId) : undefined);
  const pluginIconSrc = (channel: Channel) => {
    const plugin = pluginOf(channel);
    return plugin && channel.pluginId ? api.pluginIconURL(channel.pluginId, plugin.version) : undefined;
  };
  // A webhook channel is told apart by where it posts: method and host under
  // the name, never the full URL (paths can carry tokens). A config without a
  // parseable URL falls back to the type label.
  const webhookMeta = (channel: Channel) => {
    const method = typeof channel.config.method === "string" ? channel.config.method : "";
    let host = "";
    if (typeof channel.config.url === "string") {
      try {
        host = new URL(channel.config.url).host;
      } catch {
        host = "";
      }
    }
    const parts = [method, host].filter(Boolean);
    return parts.length > 0 ? parts.join(" · ") : t("channels.typeWebhook");
  };
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Channel | undefined>(undefined);
  const [deleting, setDeleting] = useState<Channel | undefined>(undefined);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [historyChannel, setHistoryChannel] = useState<Channel | null>(null);
  const [historyPage, setHistoryPage] = useState(1);
  const [expandedDelivery, setExpandedDelivery] = useState<number | null>(null);
  const deliveriesQuery = useChannelDeliveriesQuery(historyChannel?.id ?? null);
  const deliveries = deliveriesQuery.data ?? null;
  const historyError = deliveriesQuery.error;

  const openHistory = (channel: Channel) => {
    setHistoryChannel(channel);
    setHistoryPage(1);
    setExpandedDelivery(null);
  };

  const sendTest = async (channel: Channel) => {
    setBusyId(channel.id);
    try {
      const result = await api.testChannel(channel.id);
      const title = result.ok ? t("channels.testOk") : t("channels.testFailed");
      if (result.ok) {
        toast(title, { description: result.message });
      } else {
        toast.error(title, { description: result.message });
      }
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusyId(null);
    }
  };

  const toggleEnabled = async (channel: Channel, enabled: boolean) => {
    setBusyId(channel.id);
    try {
      // There is no dedicated enabled endpoint for channels, so the full resource is replaced.
      await api.updateChannel(channel.id, {
        name: channel.name,
        type: channel.type,
        pluginId: channel.pluginId,
        config: channel.config,
        enabled,
      });
      toast(t("channels.enabledSaved"));
      void invalidateChannelQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusyId(null);
    }
  };

  const remove = async (channel: Channel) => {
    setBusyId(channel.id);
    try {
      await api.deleteChannel(channel.id);
      toast(t("channels.deleted"));
      setDeleting(undefined);
      void invalidateChannelQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusyId(null);
    }
  };

  const channels = data ?? [];
  const HISTORY_PAGE_SIZE = 10;
  const historyTotalPages = deliveries ? Math.max(1, Math.ceil(deliveries.length / HISTORY_PAGE_SIZE)) : 1;
  const pagedDeliveries = deliveries
    ? deliveries.slice((historyPage - 1) * HISTORY_PAGE_SIZE, historyPage * HISTORY_PAGE_SIZE)
    : null;

  return (
    <>
      <PageHeader
        title={t("channels.title")}
        description={t("channels.subtitle")}
        actions={
          <>
            <RefreshButton onRefresh={() => void refetch()} busy={isFetching} />
            <Button
              size="sm"
              onClick={() => {
                setEditing(undefined);
                setFormOpen(true);
              }}
            >
              <Plus />
              {t("channels.new")}
            </Button>
          </>
        }
      />

      {error ? <ErrorBlock error={error} onRetry={() => void refetch()} /> : null}
      {isPending ? <LoadingBlock rows={4} variant="table" /> : null}

      {data ? (
        channels.length === 0 ? (
          <EmptyBlock
            message={t("channels.noChannels")}
            action={
              <Button
                size="sm"
                onClick={() => {
                  setEditing(undefined);
                  setFormOpen(true);
                }}
              >
                <Plus />
                {t("channels.new")}
              </Button>
            }
          />
        ) : (
          <Panel className="py-0">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("channels.name")}</TableHead>
                  <TableHead className="hidden sm:table-cell">{t("channels.type")}</TableHead>
                  <TableHead>{t("monitors.enabled")}</TableHead>
                  <TableHead className="w-40 text-right" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {channels.map((channel) => (
                  <TableRow key={channel.id}>
                    <TableCell className="max-w-56">
                      <div className="flex items-center gap-2.5">
                        {channel.type === "webhook" ? (
                          <span
                            aria-hidden
                            className="flex size-7 shrink-0 items-center justify-center rounded-[29%] bg-muted text-muted-foreground ring-1 ring-border/60"
                          >
                            <Globe className="size-3.5" />
                          </span>
                        ) : (
                          <PluginIcon size="sm" kind={pluginOf(channel)?.kind ?? ""} src={pluginIconSrc(channel)} />
                        )}
                        <div className="min-w-0">
                          <span className="block truncate font-medium">{channel.name}</span>
                          <span className="mt-0.5 block truncate text-[11px] font-normal text-muted-foreground">
                            {channel.type === "webhook" ? (
                              webhookMeta(channel)
                            ) : (
                              <>
                                {pluginName(channel.pluginId ?? "")}
                                {channel.pluginId && pluginName(channel.pluginId) !== channel.pluginId ? (
                                  <span className="ml-1.5 font-mono text-[11px]">{channel.pluginId}</span>
                                ) : null}
                              </>
                            )}
                          </span>
                        </div>
                      </div>
                    </TableCell>
                    <TableCell className="hidden sm:table-cell">
                      {channel.type === "webhook" ? (
                        <Chip>
                          <Globe className="size-3" />
                          {t("channels.typeWebhook")}
                        </Chip>
                      ) : (
                        <Chip>
                          <Puzzle className="size-3" />
                          {t("channels.typePlugin")}
                        </Chip>
                      )}
                    </TableCell>
                    <TableCell>
                      <Switch
                        checked={channel.enabled}
                        disabled={busyId === channel.id}
                        aria-label={t("monitors.enabled")}
                        onCheckedChange={(checked) => void toggleEnabled(channel, checked)}
                      />
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="inline-flex items-center gap-1">
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={busyId === channel.id}
                          onClick={() => void sendTest(channel)}
                        >
                          <Send />
                          {t("action.test")}
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className={ROW_ACTION}
                          disabled={busyId === channel.id}
                          aria-label={t("channels.history")}
                          onClick={() => openHistory(channel)}
                        >
                          <History />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className={ROW_ACTION}
                          disabled={busyId === channel.id}
                          aria-label={t("action.edit")}
                          onClick={() => {
                            setEditing(channel);
                            setFormOpen(true);
                          }}
                        >
                          <Pencil />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className={DANGER_ACTION}
                          disabled={busyId === channel.id}
                          aria-label={t("action.delete")}
                          onClick={() => setDeleting(channel)}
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

      {formOpen ? (
        <ChannelForm
          open={formOpen}
          onOpenChange={setFormOpen}
          channel={editing}
          onSaved={() => void invalidateChannelQueries(queryClient)}
        />
      ) : null}

      <Dialog open={historyChannel !== null} onOpenChange={(open) => !open && setHistoryChannel(null)}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto [overscroll-behavior:contain] sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>
              {historyChannel ? t("channels.historyTitle", { name: historyChannel.name }) : t("channels.deliveries")}
            </DialogTitle>
            <DialogDescription>{t("channels.deliveriesHint")}</DialogDescription>
          </DialogHeader>
          {historyError ? <ErrorBlock error={historyError} onRetry={() => void deliveriesQuery.refetch()} /> : null}
          {deliveries === null && !historyError ? <LoadingBlock rows={3} /> : null}
          {deliveries !== null && deliveries.length === 0 ? <EmptyBlock message={t("channels.noDeliveries")} /> : null}
          {deliveries !== null && deliveries.length > 0 ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("channels.deliveryAt")}</TableHead>
                  <TableHead>{t("channels.deliveryMonitor")}</TableHead>
                  <TableHead className="hidden sm:table-cell">{t("channels.deliveryEvent")}</TableHead>
                  <TableHead>{t("channels.deliveryAttempts")}</TableHead>
                  <TableHead />
                </TableRow>
              </TableHeader>
              <TableBody>
                {pagedDeliveries?.map((delivery) => (
                  <TableRow key={delivery.id}>
                    <TableCell className="num text-xs text-muted-foreground">
                      {formatDateTime(delivery.at, locale)}
                    </TableCell>
                    <TableCell className="text-xs">{delivery.monitorName || `#${delivery.monitorId}`}</TableCell>
                    <TableCell className="hidden font-mono text-xs sm:table-cell">{delivery.eventType}</TableCell>
                    <TableCell className="num text-xs">{delivery.attempts}</TableCell>
                    <TableCell className="text-xs">
                      {delivery.ok ? (
                        <span className="text-up">{t("channels.deliveryOk")}</span>
                      ) : (
                        <span className="text-down" title={delivery.error}>
                          {t("channels.deliveryFailed")}
                        </span>
                      )}
                      {delivery.error ? (
                        expandedDelivery === delivery.id ? (
                          <>
                            <p className="mt-1 max-w-96 whitespace-pre-wrap break-words text-muted-foreground">
                              {delivery.error}
                            </p>
                            <button
                              type="button"
                              className="mt-1 text-xs text-muted-foreground underline-offset-2 hover:underline"
                              onClick={() => setExpandedDelivery(null)}
                            >
                              {t("channels.hideError")}
                            </button>
                          </>
                        ) : (
                          <button
                            type="button"
                            className="mt-1 block max-w-96 truncate text-left text-muted-foreground underline-offset-2 hover:underline"
                            title={delivery.error}
                            onClick={() => setExpandedDelivery(delivery.id)}
                          >
                            {delivery.error}
                          </button>
                        )
                      ) : null}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : null}
          {deliveries && deliveries.length > HISTORY_PAGE_SIZE ? (
            <div className="flex items-center justify-between">
              <span className="num text-xs text-muted-foreground">
                {t("state.pageOf", { page: historyPage, total: historyTotalPages })}
              </span>
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={historyPage <= 1}
                  onClick={() => setHistoryPage((page) => page - 1)}
                >
                  {t("action.previous")}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={historyPage >= historyTotalPages}
                  onClick={() => setHistoryPage((page) => page + 1)}
                >
                  {t("action.next")}
                </Button>
              </div>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>

      <ConfirmActionDialog
        open={deleting !== undefined}
        onCancel={() => setDeleting(undefined)}
        title={t("channels.deleteTitle")}
        description={t("channels.deleteConfirm", { name: deleting?.name ?? "" })}
        confirmLabel={t("action.delete")}
        destructive
        busy={busyId !== null}
        onConfirm={() => deleting && void remove(deleting)}
      />
    </>
  );
}
