import { Pencil, Plus, Send, Trash2 } from "lucide-react";
import { useState } from "react";
import { ChannelForm } from "@/components/channel-form";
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import type { Channel } from "@/lib/types";
import { useAsync } from "@/lib/use-async";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";
import { toast } from "sonner";
import { DANGER_ACTION, ROW_ACTION } from "@/lib/styles";

export function ChannelsPage() {
  const { t } = useI18n();
  const { data, error, loading, reloading, reload } = useAsync(() => api.channels(), []);
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Channel | undefined>(undefined);
  const [deleting, setDeleting] = useState<Channel | undefined>(undefined);
  const [busyId, setBusyId] = useState<number | null>(null);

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
      reload();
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
      reload();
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
            <RefreshButton onRefresh={reload} busy={reloading} />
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

      {error ? <ErrorBlock error={error} onRetry={reload} /> : null}
      {loading && !data ? <LoadingBlock rows={4} /> : null}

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
                        <Badge variant="secondary">{t("channels.typeWebhook")}</Badge>
                      ) : (
                        <Badge variant="default" className="font-mono">
                          {channel.pluginId}
                        </Badge>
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
                          size="icon-sm" className={ROW_ACTION}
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
                          size="icon-sm" className={DANGER_ACTION}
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
        <ChannelForm open={formOpen} onOpenChange={setFormOpen} channel={editing} onSaved={reload} />
      ) : null}

      <AlertDialog open={deleting !== undefined} onOpenChange={(open) => !open && setDeleting(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("channels.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{t("channels.deleteConfirm", { name: deleting?.name ?? "" })}</AlertDialogDescription>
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
