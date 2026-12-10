import { MoreHorizontal, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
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
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Field, FieldDescription, FieldError as FieldErrorMessage, FieldLabel } from "@/components/ui/field";
import { CheckList } from "@/components/check-list";
import { DiscardChangesDialog, useDirtyClose } from "@/components/dirty-close-dialog";
import { listTimeZones } from "@/lib/timezones";
import { MarkdownPreview } from "@/components/markdown-preview";
import { parseBoundedInteger } from "@/lib/form-validation";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { ROW_ACTION } from "@/lib/styles";
import type {
  Maintenance,
  MaintenanceInput,
  MaintenanceRecurrence,
  MaintenanceStrategy,
  Monitor,
  StatusPage,
} from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { useMonitorsQuery } from "@/lib/queries/monitors";
import { invalidateMaintenanceQueries, useMaintenancesQuery } from "@/lib/queries/settings";
import { useStatusPagesQuery } from "@/lib/queries/status-pages";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];
const WEEKDAY_KEYS = [
  "maintenance.weekday.0",
  "maintenance.weekday.1",
  "maintenance.weekday.2",
  "maintenance.weekday.3",
  "maintenance.weekday.4",
  "maintenance.weekday.5",
  "maintenance.weekday.6",
] as const;

function emptyMaintenance(): MaintenanceInput {
  return {
    title: "",
    description: "",
    strategy: "manual",
    active: true,
    startAt: null,
    endAt: null,
    timezone: "UTC",
    recurrence: "",
    weekdays: [],
    dayOfMonth: 1,
    windowStart: "01:00",
    windowEnd: "03:00",
    monitorIds: [],
    statusPageIds: [],
  };
}

/** An ISO instant as the value a datetime-local input wants. */
function toLocalInput(iso: string | null): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function fromLocalInput(value: string): string | null {
  if (!value) return null;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date.toISOString();
}

export function MaintenancePage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const windows = useMaintenancesQuery();
  const monitors = useMonitorsQuery();
  const pages = useStatusPagesQuery();
  const [editing, setEditing] = useState<Maintenance | undefined>(undefined);
  const [formOpen, setFormOpen] = useState(false);
  const [deleting, setDeleting] = useState<Maintenance | undefined>(undefined);
  const [busy, setBusy] = useState(false);

  const remove = async (window: Maintenance) => {
    setBusy(true);
    try {
      await api.deleteMaintenance(window.id);
      toast(t("maintenance.deleted"));
      setDeleting(undefined);
      void invalidateMaintenanceQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <PageHeader
        title={t("maintenance.title")}
        description={t("maintenance.subtitle")}
        actions={
          <>
            <RefreshButton onRefresh={() => void windows.refetch()} busy={windows.isFetching} />
            <Button
              onClick={() => {
                setEditing(undefined);
                setFormOpen(true);
              }}
            >
              <Plus />
              {t("maintenance.new")}
            </Button>
          </>
        }
      />

      {windows.error ? <ErrorBlock error={windows.error} onRetry={() => void windows.refetch()} /> : null}
      {windows.isPending ? <LoadingBlock rows={4} variant="table" /> : null}

      {windows.data ? (
        windows.data.length === 0 ? (
          <EmptyBlock
            message={t("maintenance.empty")}
            action={
              <Button
                size="sm"
                onClick={() => {
                  setEditing(undefined);
                  setFormOpen(true);
                }}
              >
                <Plus />
                {t("maintenance.new")}
              </Button>
            }
          />
        ) : (
          <Panel className="divide-y divide-border/60 py-0">
            {windows.data.map((window) => (
              <div key={window.id} className="flex items-center gap-3 px-4 py-3">
                <div className="min-w-0 flex-1">
                  <p className="truncate font-medium">{window.title}</p>
                  <p className="truncate text-xs text-muted-foreground">
                    {t(`maintenance.strategy.${window.strategy}`)}
                    {window.strategy === "recurring"
                      ? ` · ${t(`maintenance.recurrence.${window.recurrence || "daily"}`)}`
                      : ""}
                    {" · "}
                    {t("maintenance.monitorCount", { count: window.monitorIds.length })}
                  </p>
                </div>
                <Badge
                  variant={window.running ? "default" : "outline"}
                  className={cn(!window.running && "text-muted-foreground")}
                >
                  {window.running
                    ? t("maintenance.running")
                    : window.active
                      ? t("maintenance.scheduled")
                      : t("maintenance.off")}
                </Badge>
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button variant="ghost" size="icon-sm" className={ROW_ACTION} aria-label={t("action.details")} />
                    }
                  >
                    <MoreHorizontal />
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem
                      onSelect={() => {
                        setEditing(window);
                        setFormOpen(true);
                      }}
                    >
                      <Pencil />
                      {t("action.edit")}
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem variant="destructive" onSelect={() => setDeleting(window)}>
                      <Trash2 />
                      {t("action.delete")}
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            ))}
          </Panel>
        )
      ) : null}

      {formOpen ? (
        <MaintenanceDialog
          window={editing}
          monitors={monitors.data ?? []}
          pages={pages.data ?? []}
          onOpenChange={setFormOpen}
          onSaved={() => {
            void invalidateMaintenanceQueries(queryClient);
            setFormOpen(false);
          }}
        />
      ) : null}

      <AlertDialog open={deleting !== undefined} onOpenChange={(open) => !open && setDeleting(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("maintenance.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("maintenance.deleteConfirm", { name: deleting?.title ?? "" })}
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
    </>
  );
}

function MaintenanceDialog({
  window,
  monitors,
  pages,
  onOpenChange,
  onSaved,
}: {
  window?: Maintenance;
  monitors: Monitor[];
  pages: StatusPage[];
  onOpenChange: (open: boolean) => void;
  onSaved: () => void;
}) {
  const { t } = useI18n();
  const [form, setForm] = useState<MaintenanceInput>(() =>
    window
      ? {
          title: window.title,
          description: window.description,
          strategy: window.strategy,
          active: window.active,
          startAt: window.startAt,
          endAt: window.endAt,
          timezone: window.timezone,
          recurrence: window.recurrence,
          weekdays: window.weekdays,
          dayOfMonth: window.dayOfMonth,
          windowStart: window.windowStart,
          windowEnd: window.windowEnd,
          monitorIds: window.monitorIds,
          statusPageIds: window.statusPageIds,
        }
      : emptyMaintenance(),
  );
  const [busy, setBusy] = useState(false);
  const [titleError, setTitleError] = useState(false);
  const [windowError, setWindowError] = useState(false);
  const [dayError, setDayError] = useState(false);
  const [initialForm] = useState(() => JSON.stringify(form));
  const dirty = JSON.stringify(form) !== initialForm;
  const dirtyClose = useDirtyClose(dirty, () => onOpenChange(false));
  const requestClose = () => {
    if (!busy) dirtyClose.requestClose();
  };

  const toggle = (values: number[], value: number) =>
    values.includes(value) ? values.filter((entry) => entry !== value) : [...values, value];

  const save = async () => {
    const badTitle = form.title.trim() === "";
    const badWindow =
      form.strategy === "single" && (form.startAt === null || form.endAt === null || form.startAt >= form.endAt);
    const badDay =
      form.strategy === "recurring" &&
      form.recurrence === "monthly" &&
      parseBoundedInteger(String(form.dayOfMonth), 1, 31) === null;
    setTitleError(badTitle);
    setWindowError(badWindow);
    setDayError(badDay);
    if (badTitle || badWindow || badDay) return;
    setBusy(true);
    try {
      if (window) await api.updateMaintenance(window.id, form);
      else await api.createMaintenance(form);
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
        <DialogContent className="max-h-[85vh] max-w-xl overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{window ? t("action.edit") : t("maintenance.new")}</DialogTitle>
            <DialogDescription>{t("maintenance.subtitle")}</DialogDescription>
          </DialogHeader>

          <div className="flex flex-col gap-3">
            <Field>
              <FieldLabel htmlFor="maintenance-title" required>
                {t("maintenance.name")}
              </FieldLabel>
              <Input
                id="maintenance-title"
                placeholder={t("maintenance.titlePlaceholder")}
                aria-invalid={titleError || undefined}
                value={form.title}
                onChange={(event) => setForm({ ...form, title: event.target.value })}
              />
              {titleError ? <FieldErrorMessage>{t("announcements.titleRequired")}</FieldErrorMessage> : null}
            </Field>
            <Field>
              <FieldLabel htmlFor="maintenance-description">{t("maintenance.description")}</FieldLabel>
              <Textarea
                id="maintenance-description"
                rows={2}
                placeholder={t("maintenance.descriptionPlaceholder")}
                value={form.description}
                onChange={(event) => setForm({ ...form, description: event.target.value })}
              />
              <FieldDescription>{t("announcements.markdownHint")}</FieldDescription>
              <MarkdownPreview source={form.description} />
            </Field>

            <Field>
              <FieldLabel htmlFor="maintenance-strategy">{t("maintenance.strategy")}</FieldLabel>
              <Select
                value={form.strategy}
                onValueChange={(value) => setForm({ ...form, strategy: value as MaintenanceStrategy })}
              >
                <SelectTrigger id="maintenance-strategy">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {(["manual", "single", "recurring"] as const).map((strategy) => (
                    <SelectItem key={strategy} value={strategy}>
                      {t(`maintenance.strategy.${strategy}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {form.strategy === "single" ? (
                <FieldDescription>{t("maintenance.strategySingleHint")}</FieldDescription>
              ) : null}
              {form.strategy === "recurring" ? (
                <FieldDescription>{t("maintenance.strategyRecurringHint")}</FieldDescription>
              ) : null}
            </Field>
            {windowError ? <FieldErrorMessage>{t("maintenance.invalidWindow")}</FieldErrorMessage> : null}

            {form.strategy === "single" ? (
              <div className="grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="maintenance-start">{t("maintenance.startAt")}</FieldLabel>
                  <Input
                    id="maintenance-start"
                    type="datetime-local"
                    value={toLocalInput(form.startAt)}
                    onChange={(event) => setForm({ ...form, startAt: fromLocalInput(event.target.value) })}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="maintenance-end">{t("maintenance.endAt")}</FieldLabel>
                  <Input
                    id="maintenance-end"
                    type="datetime-local"
                    value={toLocalInput(form.endAt)}
                    onChange={(event) => setForm({ ...form, endAt: fromLocalInput(event.target.value) })}
                  />
                </Field>
              </div>
            ) : null}

            {form.strategy === "recurring" ? (
              <>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="maintenance-recurrence">{t("maintenance.recurrence")}</FieldLabel>
                    <Select
                      value={form.recurrence || "daily"}
                      onValueChange={(value) => setForm({ ...form, recurrence: value as MaintenanceRecurrence })}
                    >
                      <SelectTrigger id="maintenance-recurrence">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {(["daily", "weekly", "monthly"] as const).map((recurrence) => (
                          <SelectItem key={recurrence} value={recurrence}>
                            {t(`maintenance.recurrence.${recurrence}`)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="maintenance-timezone">{t("maintenance.timezone")}</FieldLabel>
                    <Select
                      value={form.timezone}
                      onValueChange={(value) => value && setForm({ ...form, timezone: value })}
                    >
                      <SelectTrigger id="maintenance-timezone">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {listTimeZones(form.timezone).map((zone) => (
                          <SelectItem key={zone} value={zone}>
                            {zone}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                </div>

                {form.recurrence === "weekly" ? (
                  <Field>
                    <FieldLabel>{t("maintenance.weekdays")}</FieldLabel>
                    <div className="flex flex-wrap gap-3">
                      {WEEKDAYS.map((day) => (
                        <label key={day} className="flex items-center gap-2 text-xs">
                          <Checkbox
                            checked={form.weekdays.includes(day)}
                            onCheckedChange={() => setForm({ ...form, weekdays: toggle(form.weekdays, day) })}
                          />
                          {t(WEEKDAY_KEYS[day])}
                        </label>
                      ))}
                    </div>
                  </Field>
                ) : null}

                {form.recurrence === "monthly" ? (
                  <Field>
                    <FieldLabel htmlFor="maintenance-day">{t("maintenance.dayOfMonth")}</FieldLabel>
                    <Input
                      id="maintenance-day"
                      type="number"
                      inputMode="numeric"
                      min={1}
                      max={31}
                      placeholder="1"
                      aria-invalid={dayError || undefined}
                      value={form.dayOfMonth}
                      onChange={(event) => setForm({ ...form, dayOfMonth: Number(event.target.value) })}
                    />
                    {dayError ? <FieldErrorMessage>{t("monitors.invalidNumber")}</FieldErrorMessage> : null}
                  </Field>
                ) : null}

                <div className="grid gap-3 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="maintenance-window-start">{t("maintenance.windowStart")}</FieldLabel>
                    <Input
                      id="maintenance-window-start"
                      type="time"
                      value={form.windowStart}
                      onChange={(event) => setForm({ ...form, windowStart: event.target.value })}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="maintenance-window-end">{t("maintenance.windowEnd")}</FieldLabel>
                    <Input
                      id="maintenance-window-end"
                      type="time"
                      value={form.windowEnd}
                      onChange={(event) => setForm({ ...form, windowEnd: event.target.value })}
                    />
                  </Field>
                </div>
              </>
            ) : null}

            <Field>
              <FieldLabel>{t("maintenance.monitors")}</FieldLabel>
              <CheckList
                options={monitors.map((monitor) => ({ value: String(monitor.id), label: monitor.name }))}
                selected={form.monitorIds.map(String)}
                emptyMessage={t("state.empty")}
                onToggle={(value) => setForm({ ...form, monitorIds: toggle(form.monitorIds, Number(value)) })}
              />
            </Field>

            <Field>
              <FieldLabel>{t("maintenance.statusPages")}</FieldLabel>
              <CheckList
                options={pages.map((page) => ({ value: String(page.id), label: page.title }))}
                selected={form.statusPageIds.map(String)}
                emptyMessage={t("state.empty")}
                onToggle={(value) => setForm({ ...form, statusPageIds: toggle(form.statusPageIds, Number(value)) })}
              />
            </Field>

            <div className="flex items-center justify-between gap-3">
              <span className="text-xs font-medium">{t("maintenance.active")}</span>
              <Switch checked={form.active} onCheckedChange={(checked) => setForm({ ...form, active: checked })} />
            </div>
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
