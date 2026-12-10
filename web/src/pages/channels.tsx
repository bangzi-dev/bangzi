import { History, Pencil, Plus, Send, Trash2 } from "lucide-react";
import { useState } from "react";
import { ChannelForm } from "@/components/channel-form";
import { Chip } from "@/components/chip";
import { Panel } from "@/components/panel";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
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
import { Switch } from "@/components/ui/switch";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { Channel } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { invalidateChannelQueries, useChannelDeliveriesQuery, useChannelsQuery } from "@/lib/queries/channels";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";
import { toast } from "sonner";
import { DANGER_ACTION, ROW_ACTION } from "@/lib/styles";

export function ChannelsPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const { data, error, isPending, isFetching, refetch } = useChannelsQuery();
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Channel | undefined>(undefined);
  const [deleting, setDeleting] = useState<Channel | undefined>(undefined);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [historyChannel, setHistoryChannel] = useState<Channel | null>(null);
  const deliveriesQuery = useChannelDeliveriesQuery(historyChannel?.id ?? null);
  const deliveries = deliveriesQuery.data ?? null;
  const historyError = deliveriesQuery.error;

  const openHistory = (channel: Channel) => setHistoryChannel(channel);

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
      toast.error(errorMessage(cause));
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
      void invalidateChannelQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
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
      toast.error(errorMessage(cause));
    } finally {
      setBusyId(null);
    }
  };

  const channels = data ?? [];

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
      {isPending ? <LoadingBlock rows={4} /> : null}

      {data ? (
        channels.length === 0 ? (
          <EmptyBlock message={t("channels.noChannels")} />
        ) : (
          <Panel className="py-0">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("channels.name")}</TableHead>
                  <TableHead>{t("channels.type")}</TableHead>
                  <TableHead>{t("monitors.enabled")}</TableHead>
                  <TableHead className="w-40 text-right" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {channels.map((channel) => (
                  <TableRow key={channel.id}>
                    <TableCell className="font-medium">{channel.name}</TableCell>
                    <TableCell>
                      {channel.type === "webhook" ? (
                        <Chip>{t("channels.typeWebhook")}</Chip>
                      ) : (
                        <Chip variant="ink" className="font-mono">
                          {channel.pluginId}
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
                          aria-label={t("channels.history")}
                          onClick={() => openHistory(channel)}
                        >
                          <History />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className={ROW_ACTION}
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
        <DialogContent className="sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{t("channels.deliveries")}</DialogTitle>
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
                  <TableHead>{t("channels.deliveryEvent")}</TableHead>
                  <TableHead>{t("channels.deliveryAttempts")}</TableHead>
                  <TableHead />
                </TableRow>
              </TableHeader>
              <TableBody>
                {deliveries.map((delivery) => (
                  <TableRow key={delivery.id}>
                    <TableCell className="num text-xs text-muted-foreground">{formatDateTime(delivery.at)}</TableCell>
                    <TableCell className="text-xs">{delivery.monitorName || `#${delivery.monitorId}`}</TableCell>
                    <TableCell className="font-mono text-xs">{delivery.eventType}</TableCell>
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
                        <p className="mt-1 max-w-96 truncate text-muted-foreground">{delivery.error}</p>
                      ) : null}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : null}
        </DialogContent>
      </Dialog>

      <AlertDialog open={deleting !== undefined} onOpenChange={(open) => !open && setDeleting(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("channels.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("channels.deleteConfirm", { name: deleting?.name ?? "" })}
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
