import { Pencil, Pin, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { Panel } from "@/components/panel";
import { EmptyBlock, ErrorBlock, LoadingBlock } from "@/components/states";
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
import { CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError as FieldErrorMessage,
  FieldLabel,
} from "@/components/ui/field";
import { DiscardChangesDialog, useDirtyClose } from "@/components/dirty-close-dialog";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { DANGER_ACTION, ROW_ACTION } from "@/lib/styles";
import type { AnnouncementStyle, PageAnnouncement, PageAnnouncementInput } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { invalidateAnnouncementQueries, useAnnouncementsQuery } from "@/lib/queries/status-pages";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

const STYLES: AnnouncementStyle[] = ["info", "warning", "danger", "success"];

function emptyAnnouncement(): PageAnnouncementInput {
  return {
    title: "",
    content: "",
    style: "warning",
    pinned: false,
    active: true,
    startedAt: new Date().toISOString(),
  };
}

/** The announcements of one page: what an operator writes on it by hand. */
export function AnnouncementsPanel({ pageId }: { pageId: number }) {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const items = useAnnouncementsQuery(pageId);
  const [editing, setEditing] = useState<PageAnnouncement | undefined>(undefined);
  const [formOpen, setFormOpen] = useState(false);
  const [deleting, setDeleting] = useState<PageAnnouncement | undefined>(undefined);
  const [busy, setBusy] = useState(false);

  const remove = async (announcement: PageAnnouncement) => {
    setBusy(true);
    try {
      await api.deleteAnnouncement(pageId, announcement.id);
      toast(t("announcements.deleted"));
      setDeleting(undefined);
      void invalidateAnnouncementQueries(queryClient, pageId);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Panel>
      <CardHeader className="flex items-center justify-between">
        <CardTitle>{t("announcements.title")}</CardTitle>
        <Button
          size="sm"
          onClick={() => {
            setEditing(undefined);
            setFormOpen(true);
          }}
        >
          <Plus />
          {t("announcements.new")}
        </Button>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {items.error ? <ErrorBlock error={items.error} onRetry={() => void items.refetch()} /> : null}
        {items.isPending ? <LoadingBlock rows={3} /> : null}
        {items.data && items.data.length === 0 ? (
          <EmptyBlock
            message={t("announcements.empty")}
            action={
              <Button
                size="sm"
                onClick={() => {
                  setEditing(undefined);
                  setFormOpen(true);
                }}
              >
                <Plus />
                {t("announcements.new")}
              </Button>
            }
          />
        ) : null}

        {(items.data ?? []).map((announcement) => (
          <div key={announcement.id} className="flex items-start gap-3 rounded-xl px-3 py-2.5 ring-1 ring-border/60">
            <div className="min-w-0 flex-1">
              <p className="flex items-center gap-2 truncate text-sm font-medium">
                {announcement.pinned ? <Pin className="size-3.5 text-muted-foreground" /> : null}
                {announcement.title}
              </p>
              <p className="truncate text-xs text-muted-foreground">
                <span className={cn(!announcement.active && "text-degraded")}>
                  {announcement.active ? t("announcements.visible") : t("announcements.hidden")}
                </span>
                {" · "}
                {formatDateTime(announcement.startedAt, locale)}
                {announcement.endedAt ? ` → ${formatDateTime(announcement.endedAt, locale)}` : ""}
              </p>
            </div>
            <Badge variant="outline">{t(`announcements.style.${announcement.style}`)}</Badge>
            <Button
              variant="ghost"
              size="icon-sm"
              className={ROW_ACTION}
              aria-label={t("action.edit")}
              onClick={() => {
                setEditing(announcement);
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
              onClick={() => setDeleting(announcement)}
            >
              <Trash2 />
            </Button>
          </div>
        ))}
      </CardContent>

      {formOpen ? (
        <AnnouncementDialog
          pageId={pageId}
          announcement={editing}
          onOpenChange={setFormOpen}
          onSaved={() => {
            void invalidateAnnouncementQueries(queryClient, pageId);
            setFormOpen(false);
          }}
        />
      ) : null}

      <AlertDialog open={deleting !== undefined} onOpenChange={(open) => !open && setDeleting(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("announcements.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("announcements.deleteConfirm", { name: deleting?.title ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={busy} onClick={() => deleting && void remove(deleting)}>
              {t("action.delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Panel>
  );
}

function AnnouncementDialog({
  pageId,
  announcement,
  onOpenChange,
  onSaved,
}: {
  pageId: number;
  announcement?: PageAnnouncement;
  onOpenChange: (open: boolean) => void;
  onSaved: () => void;
}) {
  const { t } = useI18n();
  const [form, setForm] = useState<PageAnnouncementInput>(() =>
    announcement
      ? {
          title: announcement.title,
          content: announcement.content,
          style: announcement.style,
          pinned: announcement.pinned,
          active: announcement.active,
          startedAt: announcement.startedAt,
          endedAt: announcement.endedAt,
        }
      : emptyAnnouncement(),
  );
  const [busy, setBusy] = useState(false);
  const [titleError, setTitleError] = useState(false);
  const [initialForm] = useState(() => JSON.stringify(form));
  const dirty = JSON.stringify(form) !== initialForm;
  const dirtyClose = useDirtyClose(dirty, () => onOpenChange(false));
  const requestClose = () => {
    if (!busy) dirtyClose.requestClose();
  };

  const save = async () => {
    if (form.title.trim() === "") {
      setTitleError(true);
      return;
    }
    setTitleError(false);
    setBusy(true);
    try {
      if (announcement) await api.updateAnnouncement(pageId, announcement.id, form);
      else await api.createAnnouncement(pageId, form);
      toast(t("state.saved"));
      onSaved();
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <Dialog
        open
        onOpenChange={(next) => {
          if (!next) requestClose();
        }}
      >
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>{announcement ? t("action.edit") : t("announcements.new")}</DialogTitle>
            <DialogDescription>{t("announcements.description")}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <Field>
              <FieldLabel htmlFor="announcement-title" required>
                {t("announcements.name")}
              </FieldLabel>
              <Input
                id="announcement-title"
                placeholder={t("announcements.titlePlaceholder")}
                aria-invalid={titleError || undefined}
                value={form.title}
                onChange={(event) => setForm({ ...form, title: event.target.value })}
              />
              {titleError ? <FieldErrorMessage>{t("announcements.titleRequired")}</FieldErrorMessage> : null}
            </Field>
            <Field>
              <FieldLabel htmlFor="announcement-content">{t("announcements.content")}</FieldLabel>
              <Textarea
                id="announcement-content"
                rows={4}
                placeholder={t("announcements.contentPlaceholder")}
                value={form.content}
                onChange={(event) => setForm({ ...form, content: event.target.value })}
              />
              <FieldDescription>{t("announcements.markdownHint")}</FieldDescription>
              {form.content.trim() !== "" ? (
                <div className="rounded-xl px-3.5 py-2.5 ring-1 ring-border/60">
                  <p className="mb-1 text-[11px] font-medium text-muted-foreground">{t("form.preview")}</p>
                  <p className="whitespace-pre-wrap text-sm">{form.content}</p>
                </div>
              ) : null}
            </Field>
            <Field>
              <FieldLabel htmlFor="announcement-style">{t("announcements.style")}</FieldLabel>
              <Select
                value={form.style}
                onValueChange={(value) => setForm({ ...form, style: value as AnnouncementStyle })}
              >
                <SelectTrigger id="announcement-style">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {STYLES.map((style) => (
                    <SelectItem key={style} value={style}>
                      {t(`announcements.style.${style}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field orientation="horizontal">
              <FieldContent>
                <FieldLabel htmlFor="announcement-pinned">{t("announcements.pinned")}</FieldLabel>
              </FieldContent>
              <Switch
                id="announcement-pinned"
                aria-label={t("announcements.pinned")}
                checked={form.pinned}
                onCheckedChange={(checked) => setForm({ ...form, pinned: checked })}
              />
            </Field>
            <Field orientation="horizontal">
              <FieldContent>
                <FieldLabel htmlFor="announcement-active">{t("announcements.active")}</FieldLabel>
              </FieldContent>
              <Switch
                id="announcement-active"
                aria-label={t("announcements.active")}
                checked={form.active}
                onCheckedChange={(checked) => setForm({ ...form, active: checked })}
              />
            </Field>
          </div>
          <DialogFooter>
            <Button variant="outline" disabled={busy} onClick={requestClose}>
              {t("action.cancel")}
            </Button>
            <Button disabled={busy} onClick={() => void save()}>
              {t("action.save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <DiscardChangesDialog
        open={dirtyClose.confirmOpen}
        onConfirm={dirtyClose.confirmDiscard}
        onCancel={dirtyClose.cancelDiscard}
      />
    </>
  );
}
