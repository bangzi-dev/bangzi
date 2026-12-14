import { useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";
import { ArrowLeft, Check, ChevronDown, FlaskConical, LoaderCircle } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import {
  Field,
  FieldLabel,
  FieldDescription,
  FieldError as FieldErrorMessage,
  FieldContent,
} from "@/components/ui/field";
import { SchemaForm } from "@/components/schema-form";
import { DurationField } from "@/components/duration-field";
import { TagsField } from "@/components/tags-field";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import { CheckList } from "@/components/check-list";
import { DiscardChangesDialog, useDirtyForm } from "@/components/dirty-close-dialog";
import { usePluginConfigForm } from "@/lib/use-plugin-config-form";
import { KindIcon } from "@/components/kind-icon";
import { PluginPicker } from "@/components/plugin-picker";
import { ErrorBlock } from "@/components/states";
import { Panel } from "@/components/panel";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { api } from "@/lib/api";
import { monitorConfigSchema } from "@/lib/monitor-schemas";
import { localizeSchema } from "@/lib/plugin-i18n";
import type { CheckOutcome, Monitor, MonitorInput, MonitorKind } from "@/lib/types";
import { useChannelsQuery } from "@/lib/queries/channels";
import { usePluginQuery, usePluginsQuery } from "@/lib/queries/plugins";
import { useProbesQuery } from "@/lib/queries/probes";
import { invalidateMonitorQueries } from "@/lib/queries/monitors";
import { useI18n } from "@/lib/use-i18n";
import { navigate, type Route } from "@/lib/router";
import { parseBoundedInteger } from "@/lib/form-validation";
import { formatDuration, formatLatency } from "@/lib/format";
import { MONITOR_KINDS, NO_PLUGIN, monitorKindLabel } from "@/lib/kind-label";
import { cn, errorMessage, parseTags, toggleValue } from "@/lib/utils";
import { toast } from "sonner";

function quorumOf(policy: string | undefined): number | undefined {
  const match = /^quorum:(\d+)$/.exec(policy ?? "");
  return match ? Number(match[1]) : undefined;
}

/** Stored policies serialize quorum as `quorum:N`; the select works with the bare kind. */
function policyOf(policy: string | undefined): string {
  if (policy?.startsWith("quorum:")) return "quorum";
  return policy === "all" || policy === "any" ? policy : "any";
}

// Duration bounds mirror the server (internal/server/api_monitors.go) so the
// form rejects the same values the API would, and can say the allowed range
// on the field instead of failing only after a round-trip.
const INTERVAL_MIN_SEC = 10;
const INTERVAL_MAX_SEC = 86400;
const TIMEOUT_MIN_SEC = 1;
const TIMEOUT_MAX_SEC = 300;
const RETRY_INTERVAL_MIN_SEC = 5;
const REMIND_MAX_MIN = 10080;

// Scrolls the first invalid field into view and focuses it. Submit-time
// validation renders aria-invalid after this runs, so defer to the next frame.
function focusFirstInvalidField() {
  // Double frame: the invalid state that makes the field match may not have
  // committed by the first frame.
  requestAnimationFrame(() =>
    requestAnimationFrame(() => {
      const el = document.querySelector<HTMLElement>('[aria-invalid="true"]');
      el?.scrollIntoView({ behavior: "smooth", block: "center" });
      el?.focus({ preventScroll: true });
    }),
  );
}

function NumberField({
  id,
  label,
  value,
  min,
  onChange,
  errorText,
  description,
  className,
}: {
  id: string;
  label: string;
  value: string;
  min: number;
  onChange: (value: string) => void;
  errorText?: string;
  description?: string;
  className?: string;
}) {
  return (
    <Field data-invalid={errorText || undefined} className={className}>
      <FieldLabel htmlFor={id} required>
        {label}
      </FieldLabel>
      <Input
        id={id}
        type="number"
        inputMode="numeric"
        min={min}
        value={value}
        aria-invalid={errorText ? true : undefined}
        onChange={(event) => onChange(event.target.value)}
        required
      />
      {errorText ? (
        <FieldErrorMessage>{errorText}</FieldErrorMessage>
      ) : description ? (
        <FieldDescription>{description}</FieldDescription>
      ) : null}
    </Field>
  );
}

/**
 * A card that can fold away, showing a one-line summary of its current
 * values while collapsed. Optional sections (locations, notifications,
 * timing, other) start folded at their defaults; required/core sections stay expanded
 * via FormSection. Callers own the open state so non-default stored
 * values and errors can force a section open.
 */
function CollapsibleCard({
  id,
  title,
  summary,
  open,
  onOpenChange,
  children,
}: {
  id: string;
  title: string;
  summary: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  children: ReactNode;
}) {
  return (
    <Panel id={id} className="scroll-mt-6 px-(--card-spacing)">
      <Collapsible open={open} onOpenChange={onOpenChange}>
        <CollapsibleTrigger
          render={
            <button
              type="button"
              className="flex w-full items-center justify-between gap-4 rounded-md text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
            />
          }
        >
          <span className="min-w-0">
            <span className="block text-base font-semibold tracking-tight">{title}</span>
            {!open ? <span className="mt-1 block truncate text-sm text-muted-foreground">{summary}</span> : null}
          </span>
          <ChevronDown className={cn("size-4 shrink-0 transition-transform", open && "rotate-180")} aria-hidden />
        </CollapsibleTrigger>
        <CollapsibleContent className="pt-4">
          <div className="flex flex-col gap-4">{children}</div>
        </CollapsibleContent>
      </Collapsible>
    </Panel>
  );
}

/** One task-sized section of the page: a titled card, not a flat heading. */
function FormSection({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <Panel id={id} className="scroll-mt-6 px-(--card-spacing)">
      <h2 className="text-base font-semibold tracking-tight">{title}</h2>
      <div className="flex flex-col gap-4">{children}</div>
    </Panel>
  );
}

/**
 * Probe/channel choice as toggle chips: at a glance the page shows what is
 * selected, without a bordered scroll box that is taller than the choice
 * itself. Long lists keep the searchable checklist instead of wrapping
 * into many rows of chips.
 */
function OptionChips({
  options,
  selected,
  emptyMessage,
  emptyAction,
  onToggle,
}: {
  options: Array<{ value: string; label: string }>;
  selected: readonly string[];
  emptyMessage: string;
  emptyAction?: ReactNode;
  onToggle: (value: string) => void;
}) {
  if (options.length === 0) {
    return (
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <p className="text-sm text-muted-foreground">{emptyMessage}</p>
        {emptyAction}
      </div>
    );
  }
  if (options.length > 8) {
    return <CheckList options={options} selected={selected} emptyMessage={emptyMessage} onToggle={onToggle} />;
  }
  return (
    <div className="flex flex-wrap gap-1.5">
      {options.map((option) => {
        const active = selected.includes(option.value);
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={active}
            onClick={() => onToggle(option.value)}
            className={cn(
              "inline-flex max-w-full items-center gap-1.5 rounded-full border px-3 py-1.5 text-sm transition-colors outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50",
              active
                ? "border-brand/40 bg-brand-soft font-medium text-brand-ink"
                : "border-border bg-background text-foreground/75 hover:bg-muted hover:text-foreground",
            )}
          >
            {active ? <Check className="size-3.5 shrink-0" aria-hidden /> : null}
            <span className="truncate">{option.label}</span>
          </button>
        );
      })}
    </div>
  );
}

function scrollToSection(id: string) {
  document.getElementById(id)?.scrollIntoView({ behavior: "smooth", block: "start" });
}

export function MonitorForm({
  monitor,
  cloneFrom,
  presetKind,
}: {
  monitor?: Monitor;
  /** Seeds a new monitor from an existing one's settings (without its secrets or push token). */
  cloneFrom?: Monitor;
  /** Pre-selects the type when creating a monitor; ignored when editing. */
  presetKind?: MonitorKind;
}) {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const source = monitor ?? cloneFrom;
  const [name, setName] = useState(monitor?.name ?? (cloneFrom ? `${cloneFrom.name}${t("monitors.cloneSuffix")}` : ""));
  const [kind, setKind] = useState<MonitorKind>(source?.kind ?? presetKind ?? "http");
  const [pluginId, setPluginId] = useState(source?.pluginId ?? NO_PLUGIN);
  const [target, setTarget] = useState(
    monitor?.target ?? (cloneFrom && cloneFrom.kind !== "push" ? cloneFrom.target : ""),
  );
  const [intervalSec, setIntervalSec] = useState(String(source?.intervalSec ?? 60));
  const [timeoutSec, setTimeoutSec] = useState(String(source?.timeoutSec ?? 10));
  const [retries, setRetries] = useState(String(source?.retries ?? 2));
  const [retryIntervalSec, setRetryIntervalSec] = useState(String(source?.retryIntervalSec ?? 30));
  const [remindAfterMin, setRemindAfterMin] = useState(String(source?.remindAfterMin ?? 0));
  const [policy, setPolicy] = useState(policyOf(source?.probePolicy));
  const [quorum, setQuorum] = useState(String(quorumOf(source?.probePolicy) ?? 2));
  const [tags, setTags] = useState<string[]>(source?.tags ?? []);
  const [probeIds, setProbeIds] = useState<string[]>(source?.probeIds ?? ["local"]);
  const [channelIds, setChannelIds] = useState<number[]>(source?.channelIds ?? []);
  const [enabled, setEnabled] = useState(source?.enabled ?? true);
  const [error, setError] = useState<unknown>(null);
  const [submitting, setSubmitting] = useState(false);
  const [numericErrors, setNumericErrors] = useState<Record<string, string>>({});
  const [pluginInvalid, setPluginInvalid] = useState(false);
  const [lowIntervalConfirmOpen, setLowIntervalConfirmOpen] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testOutcome, setTestOutcome] = useState<CheckOutcome | null>(null);
  const [testError, setTestError] = useState<string | null>(null);
  // Null until toggled: the timing section starts collapsed at its sensible
  // defaults and expands itself when a stored monitor carries non-default
  // timing, mirroring the schema form's advanced-fields rule.
  const [timingOpen, setTimingOpen] = useState<boolean | null>(null);
  const [locationsOpen, setLocationsOpen] = useState<boolean | null>(null);
  const [notifyOpen, setNotifyOpen] = useState<boolean | null>(null);
  const [otherOpen, setOtherOpen] = useState<boolean | null>(null);
  // A sub-20s interval the user touched this visit asks once before saving;
  // an untouched stored short interval does not nag.
  const lowIntervalEdited = useRef(false);
  const lowIntervalConfirmed = useRef(false);

  const channelsQuery = useChannelsQuery();
  const probesQuery = useProbesQuery();
  const pluginsQuery = usePluginsQuery();
  const pluginDetail = usePluginQuery(kind === "plugin" && pluginId !== NO_PLUGIN ? pluginId : null);

  const schema = useMemo(() => {
    if (kind !== "plugin") return monitorConfigSchema(kind, t);
    return localizeSchema(
      pluginDetail.data?.configSchema ?? pluginDetail.data?.manifest.configSchema,
      pluginDetail.data?.manifest.i18n,
      locale,
    );
  }, [kind, t, locale, pluginDetail.data]);

  const pluginForm = usePluginConfigForm(schema, source?.config, monitor?.secrets);

  const channels = channelsQuery.data ?? [];
  const probes = probesQuery.data ?? [];
  const checkPlugins = (pluginsQuery.data ?? []).filter((plugin) => plugin.kind === "check" && plugin.enabled);

  const probeOptions = [
    { value: "local", label: "local" },
    ...probes.map((probe) => ({ value: probe.id, label: `${probe.name} · ${probe.location}` })),
  ];
  const channelOptions = channels.map((channel) => ({ value: String(channel.id), label: channel.name }));

  const formState = {
    name,
    kind,
    pluginId,
    target,
    intervalSec,
    timeoutSec,
    retries,
    retryIntervalSec,
    remindAfterMin,
    policy,
    quorum,
    tags,
    probeIds,
    channelIds,
    enabled,
  };
  const backRoute: Route = monitor ? { name: "monitor", id: monitor.id } : { name: "monitors" };
  const dirtyForm = useDirtyForm(formState, submitting, () => navigate(backRoute), pluginForm.configDirty);
  const requestClose = dirtyForm.requestClose;
  // A full page has no backdrop to guard: warn on refresh/close instead.
  useEffect(() => {
    if (!dirtyForm.dirty) return;
    const handler = (event: BeforeUnloadEvent) => {
      event.preventDefault();
    };
    window.addEventListener("beforeunload", handler);
    return () => window.removeEventListener("beforeunload", handler);
  }, [dirtyForm.dirty]);
  // A test verdict belongs to the exact settings it ran against: changing
  // any field afterwards expires it instead of leaving a stale pass on screen.
  const formSignature = JSON.stringify(formState) + JSON.stringify(pluginForm.values);
  const testSignature = useRef<string | null>(null);
  useEffect(() => {
    if (testSignature.current !== null && testSignature.current !== formSignature) {
      testSignature.current = null;
      setTestOutcome(null);
      setTestError(null);
    }
  }, [formSignature]);
  const targetPlaceholder =
    kind === "http"
      ? t("monitors.targetPlaceholder.http")
      : kind === "tcp"
        ? t("monitors.targetPlaceholder.tcp")
        : kind === "push"
          ? t("monitors.targetPlaceholder.push")
          : t("monitors.targetPlaceholder.host");

  const rangeDescription = (minSec: number, maxSec: number) =>
    t("monitors.durationRange", { min: formatDuration(minSec, locale), max: formatDuration(maxSec, locale) });
  const intervalTotal = parseBoundedInteger(intervalSec, 1, INTERVAL_MAX_SEC);
  const timeoutTotal = parseBoundedInteger(timeoutSec, 1, TIMEOUT_MAX_SEC);
  const timeoutWarning =
    intervalTotal !== null && timeoutTotal !== null && timeoutTotal >= intervalTotal
      ? t("monitors.timeoutExceedsInterval")
      : undefined;
  const retriesAmount = parseBoundedInteger(retries, 0, 20);
  const retryDisabled = retriesAmount === 0;
  const lowIntervalWarning =
    intervalTotal !== null && intervalTotal < 20 && !numericErrors.intervalSec
      ? t("monitors.lowIntervalWarning")
      : undefined;
  const retryTotal = parseBoundedInteger(retryIntervalSec, 1, INTERVAL_MAX_SEC);
  const retryLowWarning =
    !retryDisabled && retryTotal !== null && retryTotal < 20 && !numericErrors.retryIntervalSec
      ? t("monitors.lowIntervalWarning")
      : undefined;
  // Keep a retry interval that still mirrors the old check interval in step
  // when the check interval changes (the two were linked, not chosen apart).
  const handleIntervalChange = (next: string) => {
    lowIntervalEdited.current = true;
    setRetryIntervalSec((current) => (current === intervalSec ? next : current));
    setIntervalSec(next);
  };
  const handleRetryIntervalChange = (next: string) => {
    lowIntervalEdited.current = true;
    setRetryIntervalSec(next);
  };
  const confirmLowInterval = () => {
    setLowIntervalConfirmOpen(false);
    lowIntervalConfirmed.current = true;
    (document.getElementById("monitor-form") as HTMLFormElement | null)?.requestSubmit();
  };
  const targetWarning = (() => {
    const value = target.trim();
    if (value === "") return undefined;
    if (kind === "http") {
      try {
        const url = new URL(value);
        if (url.protocol === "http:" || url.protocol === "https:") return undefined;
      } catch {
        // fall through to the warning
      }
      return t("monitors.targetWarnUrl");
    }
    if (kind === "tcp") {
      const match = /^(.+):(\d+)$/.exec(value);
      const port = match ? Number(match[2]) : Number.NaN;
      if (match && match[1]?.trim() && port >= 1 && port <= 65535) return undefined;
      return t("monitors.targetWarnHostPort");
    }
    if (kind === "dns" || kind === "icmp") {
      if (/^\S+$/.test(value) && !/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) return undefined;
      return t("monitors.targetWarnHost");
    }
    return undefined;
  })();
  const policyPreview =
    policy === "quorum"
      ? t("monitors.policyPreviewQuorum", { count: quorum.trim() === "" ? "?" : quorum.trim() })
      : policy === "all"
        ? t("monitors.policyPreviewAll")
        : t("monitors.policyPreviewAny");
  const errorRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (error) errorRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  }, [error]);
  const remindAmount = Number(remindAfterMin);
  const remindSecondsValue =
    Number.isFinite(remindAmount) && remindAfterMin.trim() !== "" ? String(remindAmount * 60) : "";

  // Timing lives in Advanced settings: collapsed while it holds the
  // defaults a new monitor ships with, expanded when a stored monitor
  // carries its own timing or a validation error needs a visible field.
  const timingHasError = ["intervalSec", "timeoutSec", "retries", "retryIntervalSec"].some((key) => numericErrors[key]);
  const timingIsDefault = intervalTotal === 60 && timeoutTotal === 10 && retriesAmount === 2 && retryTotal === 30;
  const timingShown = timingHasError || (timingOpen ?? !timingIsDefault);
  const timingSummary = [
    `${t("monitors.interval")} ${intervalTotal !== null ? formatDuration(intervalTotal, locale) : intervalSec || "—"}`,
    `${t("monitors.timeout")} ${timeoutTotal !== null ? formatDuration(timeoutTotal, locale) : timeoutSec || "—"}`,
    `${t("monitors.retries")} ${retries.trim() || "0"}`,
  ].join(" · ");

  // Locations, notifications, and Other follow the same rule as timing:
  // folded while they hold the defaults a new monitor ships with,
  // expanded when a stored monitor carries non-default values there or
  // a validation error needs a visible field. The summary keeps the
  // folded state legible, so a monitor with no channel still reads as one.
  const locationsHasError = Boolean(numericErrors.quorum);
  const locationsIsDefault = probeIds.length === 1 && probeIds[0] === "local" && policy === "any";
  const locationsShown = locationsHasError || (locationsOpen ?? !locationsIsDefault);
  const locationsSummary = [
    probeOptions
      .filter((option) => probeIds.includes(option.value))
      .map((option) => option.label)
      .join(", "),
    policyPreview,
  ]
    .filter(Boolean)
    .join(" · ");
  const notifyHasError = Boolean(numericErrors.remindAfterMin);
  const notifyIsDefault = channelIds.length === 0 && remindAmount === 0;
  const notifyShown = notifyHasError || (notifyOpen ?? !notifyIsDefault);
  const notifySummary = [
    channelOptions
      .filter((option) => channelIds.includes(Number(option.value)))
      .map((option) => option.label)
      .join(", "),
    remindAmount === 0
      ? t("monitors.remindPresetNone")
      : `${t("monitors.remindAfter")} ${formatDuration(remindAmount * 60, locale)}`,
  ]
    .filter(Boolean)
    .join(" · ");
  const otherShown = otherOpen ?? (tags.length > 0 || !enabled);
  const otherSummary = `${enabled ? t("monitors.enabled") : t("monitors.paused")}${tags.length > 0 ? ` · ${tags.join(", ")}` : ""}`;

  // Validates the whole form and builds the payload, or reports the first
  // problem on its field and returns null. Shared by save and draft-test so
  // both always test/save exactly the same configuration.
  const buildInput = (): MonitorInput | null => {
    testSignature.current = null;
    setTestOutcome(null);
    setTestError(null);
    if (kind === "plugin" && pluginId === NO_PLUGIN) {
      setPluginInvalid(true);
      return null;
    }
    if (!pluginForm.validate()) {
      focusFirstInvalidField();
      return null;
    }

    // Bounds mirror the server so an out-of-range value is caught here, on
    // its own field, instead of failing after a round-trip.
    const rangeError = (minSec: number, maxSec: number) =>
      t("monitors.invalidDuration", {
        min: formatDuration(minSec, locale),
        max: formatDuration(maxSec, locale),
      });
    const intervalParsed = parseBoundedInteger(intervalSec, INTERVAL_MIN_SEC, INTERVAL_MAX_SEC);
    const timeoutParsed = parseBoundedInteger(timeoutSec, TIMEOUT_MIN_SEC, TIMEOUT_MAX_SEC);
    const retriesParsed = parseBoundedInteger(retries, 0, 20);
    const retryParsed = parseBoundedInteger(retryIntervalSec, RETRY_INTERVAL_MIN_SEC);
    const remindParsed = parseBoundedInteger(remindAfterMin, 0, REMIND_MAX_MIN);
    const quorumParsed = policy === "quorum" ? parseBoundedInteger(quorum, 2) : 2;
    const fieldErrors: Record<string, string> = {};
    if (intervalParsed === null) fieldErrors.intervalSec = rangeError(INTERVAL_MIN_SEC, INTERVAL_MAX_SEC);
    if (timeoutParsed === null) fieldErrors.timeoutSec = rangeError(TIMEOUT_MIN_SEC, TIMEOUT_MAX_SEC);
    if (retriesParsed === null) fieldErrors.retries = t("monitors.invalidNumber");
    // With retries at 0 the retry-interval field is not rendered, so its
    // value must not block the save; the payload falls back to the interval.
    if (retriesParsed !== 0) {
      if (retryParsed === null) fieldErrors.retryIntervalSec = rangeError(RETRY_INTERVAL_MIN_SEC, INTERVAL_MAX_SEC);
      else if (intervalParsed !== null && retryParsed > intervalParsed)
        fieldErrors.retryIntervalSec = t("monitors.retryIntervalExceedsInterval");
    }
    if (remindParsed === null) fieldErrors.remindAfterMin = rangeError(0, REMIND_MAX_MIN * 60);
    if (quorumParsed === null) fieldErrors.quorum = t("monitors.invalidNumber");
    setNumericErrors(fieldErrors);
    if (Object.keys(fieldErrors).length > 0) {
      focusFirstInvalidField();
      return null;
    }

    return {
      name,
      kind,
      pluginId: kind === "plugin" && pluginId !== NO_PLUGIN ? pluginId : undefined,
      // A kind switch into push must not turn the previous target text into
      // the push token; fresh push monitors get a generated one.
      target: kind === "push" ? (monitor?.kind === "push" ? target : "") : target,
      // Unknown keys from an earlier plugin version survive an edit that no longer renders them.
      config: { ...source?.config, ...pluginForm.build() },
      intervalSec: intervalParsed as number,
      timeoutSec: timeoutParsed as number,
      retries: retriesParsed as number,
      retryIntervalSec: (retryParsed ?? intervalParsed) as number,
      remindAfterMin: remindParsed as number,
      probePolicy: policy === "quorum" ? `quorum:${quorumParsed}` : policy,
      channelIds,
      probeIds,
      tags: parseTags(tags.join(",")),
      enabled,
    };
  };

  const runTest = async () => {
    const input = buildInput();
    if (!input) return;
    const signature = formSignature;
    setTesting(true);
    try {
      setTestOutcome(await api.testMonitor(input, monitor?.id));
      testSignature.current = signature;
    } catch (cause) {
      setTestOutcome(null);
      setTestError(errorMessage(cause, () => t("state.networkError")));
      testSignature.current = signature;
    } finally {
      setTesting(false);
    }
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const input = buildInput();
    if (!input) return;
    if (
      lowIntervalEdited.current &&
      !lowIntervalConfirmed.current &&
      (input.intervalSec < 20 || (input.retries > 0 && input.retryIntervalSec < 20))
    ) {
      setLowIntervalConfirmOpen(true);
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const saved = monitor ? await api.updateMonitor(monitor.id, input) : await api.createMonitor(input);
      toast(monitor ? t("monitors.updated") : t("monitors.created"));
      await invalidateMonitorQueries(queryClient, saved.id);
      navigate({ name: "monitor", id: saved.id });
    } catch (cause) {
      setError(cause);
    } finally {
      setSubmitting(false);
    }
  };

  // The rail is a plain section index: titles only, so every row has the
  // same height. Explanations stay with their fields inside the cards.
  const railItems = [
    { id: "monitor-section-basic", title: t("monitors.sectionBasic") },
    ...(pluginForm.fields.length > 0 ? [{ id: "monitor-section-config", title: t("monitors.config") }] : []),
    {
      id: "monitor-section-locations",
      title: t("monitors.sectionLocations"),
      expand: () => setLocationsOpen(true),
    },
    {
      id: "monitor-section-notify",
      title: t("channels.title"),
      expand: () => setNotifyOpen(true),
    },
    {
      id: "monitor-section-timing",
      title: t("monitors.sectionTiming"),
      expand: () => setTimingOpen(true),
    },
    { id: "monitor-section-other", title: t("monitors.sectionOther"), expand: () => setOtherOpen(true) },
  ];

  return (
    <>
      <form id="monitor-form" className="flex flex-col gap-6" onSubmit={submit}>
        <div className="flex flex-col">
          <button
            type="button"
            onClick={requestClose}
            className="inline-flex items-center gap-1.5 self-start rounded-md text-sm text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
          >
            <ArrowLeft className="size-4" aria-hidden />
            {t("action.back")}
          </button>
          <h1 className="mt-4 text-2xl font-semibold tracking-tight">
            {monitor ? t("monitors.edit") : t("monitors.new")}
          </h1>
          <p className="mt-1.5 text-sm text-muted-foreground">{t("monitors.subtitle")}</p>
        </div>

        {error ? (
          <div ref={errorRef}>
            <ErrorBlock error={errorMessage(error, () => t("state.networkError"))} />
          </div>
        ) : null}

        <div className="grid items-start gap-6 lg:grid-cols-[240px_minmax(0,1fr)]">
          <aside className="sticky top-6 hidden pt-2 lg:block">
            <nav className="flex flex-col gap-1">
              {railItems.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => {
                    item.expand?.();
                    scrollToSection(item.id);
                  }}
                  className="flex h-11 items-center rounded-lg px-3 text-left transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50"
                >
                  <span className="block text-sm font-medium">{item.title}</span>
                </button>
              ))}
            </nav>
          </aside>

          <div className="flex min-w-0 flex-col gap-5">
            <FormSection id="monitor-section-basic" title={t("monitors.sectionBasic")}>
              <Field>
                <FieldLabel htmlFor="monitor-name" required>
                  {t("monitors.name")}
                </FieldLabel>
                <Input
                  autoFocus={!monitor}
                  id="monitor-name"
                  placeholder={t("monitors.namePlaceholder")}
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  required
                />
              </Field>

              <Field>
                <FieldLabel id="monitor-kind-label">{t("monitors.kind")}</FieldLabel>
                <div
                  aria-labelledby="monitor-kind-label"
                  className="grid auto-rows-fr grid-cols-2 items-stretch gap-2 sm:grid-cols-3"
                >
                  {MONITOR_KINDS.map((option) => {
                    const active = kind === option;
                    return (
                      <button
                        key={option}
                        type="button"
                        aria-pressed={active}
                        onClick={() => setKind(option)}
                        className={cn(
                          "inline-flex h-full w-full items-center gap-2 rounded-xl border px-3 py-2.5 text-left text-sm transition-colors outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50",
                          active
                            ? "border-brand/40 bg-brand-soft font-medium text-brand-ink"
                            : "border-border bg-background text-foreground/75 hover:bg-muted hover:text-foreground",
                        )}
                      >
                        <KindIcon kind={option} />
                        <span className="min-w-0 leading-snug">{monitorKindLabel(t, option)}</span>
                      </button>
                    );
                  })}
                </div>
              </Field>

              {kind === "plugin" ? (
                <PluginPicker
                  id="monitor-plugin"
                  label={t("monitors.plugin")}
                  value={pluginId === NO_PLUGIN ? "" : pluginId}
                  onChange={(next) => {
                    setPluginId(next);
                    setPluginInvalid(false);
                  }}
                  plugins={checkPlugins}
                  loading={pluginsQuery.isPending}
                  invalid={pluginInvalid}
                  errorText={pluginInvalid ? t("monitors.pluginRequired") : undefined}
                  placeholder={t("monitors.selectPlugin")}
                  emptyTitle={t("monitors.noCheckPlugins")}
                />
              ) : null}

              <Field>
                <FieldLabel htmlFor="monitor-target" required={kind !== "push"}>
                  {t("monitors.target")}
                </FieldLabel>
                {kind === "push" ? (
                  <Input
                    id="monitor-target"
                    className="font-mono"
                    placeholder={targetPlaceholder}
                    value={target}
                    readOnly
                  />
                ) : (
                  <Input
                    id="monitor-target"
                    className="font-mono"
                    inputMode={kind === "http" ? "url" : "text"}
                    placeholder={targetPlaceholder}
                    value={target}
                    onChange={(event) => setTarget(event.target.value)}
                    required
                  />
                )}
                {kind === "push" ? (
                  <FieldDescription>{t("monitors.pushTargetHint")}</FieldDescription>
                ) : (
                  <>
                    {targetWarning ? (
                      <p className="text-xs leading-normal text-amber-700 dark:text-amber-400">{targetWarning}</p>
                    ) : null}
                    <FieldDescription>{t("monitors.targetHint")}</FieldDescription>
                  </>
                )}
              </Field>
            </FormSection>

            {pluginForm.fields.length > 0 ? (
              <FormSection id="monitor-section-config" title={t("monitors.config")}>
                <SchemaForm
                  fields={pluginForm.fields}
                  values={pluginForm.values}
                  errors={pluginForm.errors}
                  idPrefix="monitor-config"
                  columns
                  onChange={pluginForm.onChange}
                />
              </FormSection>
            ) : null}

            <CollapsibleCard
              id="monitor-section-locations"
              title={t("monitors.sectionLocations")}
              summary={locationsSummary}
              open={locationsShown}
              onOpenChange={setLocationsOpen}
            >
              <Field>
                <FieldLabel className="sr-only">{t("monitors.probes")}</FieldLabel>
                <OptionChips
                  options={probeOptions}
                  selected={probeIds}
                  emptyMessage={t("state.empty")}
                  onToggle={(value) => setProbeIds((current) => toggleValue(current, value))}
                />
                <FieldDescription>{t("monitors.probesHint")}</FieldDescription>
              </Field>

              <Field>
                <FieldLabel htmlFor="monitor-policy">{t("monitors.probePolicy")}</FieldLabel>
                <Select value={policy} onValueChange={(value) => value && setPolicy(value)}>
                  <SelectTrigger id="monitor-policy">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="any">{t("monitors.policyAny")}</SelectItem>
                    <SelectItem value="all">{t("monitors.policyAll")}</SelectItem>
                    <SelectItem value="quorum">{t("monitors.policyQuorum")}</SelectItem>
                  </SelectContent>
                </Select>
                {policy === "quorum" ? (
                  <div className="flex items-center gap-2">
                    <span className="text-xs text-muted-foreground">{t("monitors.policyQuorumLabel")}</span>
                    <Input
                      id="monitor-quorum"
                      aria-label={t("monitors.policyQuorumCount")}
                      className="w-20"
                      type="number"
                      inputMode="numeric"
                      min={2}
                      placeholder="2"
                      aria-invalid={numericErrors.quorum ? true : undefined}
                      value={quorum}
                      onChange={(event) => setQuorum(event.target.value)}
                    />
                    {numericErrors.quorum ? <FieldErrorMessage>{t("monitors.invalidNumber")}</FieldErrorMessage> : null}
                  </div>
                ) : null}
                <FieldDescription>{policyPreview}</FieldDescription>
              </Field>
            </CollapsibleCard>

            <CollapsibleCard
              id="monitor-section-notify"
              title={t("channels.title")}
              summary={notifySummary}
              open={notifyShown}
              onOpenChange={setNotifyOpen}
            >
              <Field>
                <FieldLabel className="sr-only">{t("monitors.channels")}</FieldLabel>
                <OptionChips
                  options={channelOptions}
                  selected={channelIds.map(String)}
                  emptyMessage={t("channels.noChannels")}
                  emptyAction={
                    <a
                      href="#/channels"
                      target="_blank"
                      rel="noreferrer"
                      className="text-sm font-medium text-brand-ink underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
                    >
                      {t("channels.new")}
                    </a>
                  }
                  onToggle={(value) => setChannelIds((current) => toggleValue(current, Number(value)))}
                />
                <FieldDescription>{t("monitors.channelsHint")}</FieldDescription>
              </Field>

              <DurationField
                id="monitor-remind"
                label={t("monitors.remindAfter")}
                value={remindSecondsValue}
                units={["minute", "hour", "day"]}
                invalid={numericErrors.remindAfterMin}
                description={t("monitors.remindAfterHint")}
                presets={[
                  { seconds: 0, label: t("monitors.remindPresetNone") },
                  { seconds: 3600 },
                  { seconds: 21600 },
                  { seconds: 86400 },
                ]}
                onChange={(seconds) => setRemindAfterMin(seconds === "" ? "" : String(Number(seconds) / 60))}
              />
            </CollapsibleCard>

            <CollapsibleCard
              id="monitor-section-timing"
              title={t("monitors.sectionTiming")}
              summary={timingSummary}
              open={timingShown}
              onOpenChange={setTimingOpen}
            >
              <div className="grid gap-4 sm:grid-cols-2">
                <DurationField
                  id="monitor-interval"
                  label={t("monitors.interval")}
                  value={intervalSec}
                  invalid={numericErrors.intervalSec}
                  warning={lowIntervalWarning}
                  description={rangeDescription(INTERVAL_MIN_SEC, INTERVAL_MAX_SEC)}
                  presets={[60, 300, 1800, 3600].map((seconds) => ({ seconds }))}
                  onChange={handleIntervalChange}
                />
                <DurationField
                  id="monitor-timeout"
                  label={t("monitors.timeout")}
                  value={timeoutSec}
                  units={["second", "minute"]}
                  invalid={numericErrors.timeoutSec}
                  warning={timeoutWarning}
                  description={rangeDescription(TIMEOUT_MIN_SEC, TIMEOUT_MAX_SEC)}
                  onChange={setTimeoutSec}
                />
                <NumberField
                  id="monitor-retries"
                  label={t("monitors.retries")}
                  value={retries}
                  min={0}
                  errorText={numericErrors.retries}
                  onChange={setRetries}
                />
                {!retryDisabled ? (
                  <DurationField
                    id="monitor-retry-interval"
                    label={t("monitors.retryInterval")}
                    value={retryIntervalSec}
                    invalid={numericErrors.retryIntervalSec}
                    warning={retryLowWarning}
                    description={rangeDescription(RETRY_INTERVAL_MIN_SEC, INTERVAL_MAX_SEC)}
                    onChange={handleRetryIntervalChange}
                  />
                ) : null}
              </div>
            </CollapsibleCard>

            <CollapsibleCard
              id="monitor-section-other"
              title={t("monitors.sectionOther")}
              summary={otherSummary}
              open={otherShown}
              onOpenChange={setOtherOpen}
            >
              <TagsField
                id="monitor-tags"
                label={t("monitors.tags")}
                value={tags}
                placeholder={t("monitors.tagsPlaceholder")}
                description={t("monitors.tagsHint")}
                onChange={setTags}
              />

              <Field orientation="horizontal" className="border-t pt-3">
                <FieldContent>
                  <FieldLabel htmlFor="monitor-enabled">{t("monitors.enabled")}</FieldLabel>
                </FieldContent>
                <Switch
                  id="monitor-enabled"
                  aria-label={t("monitors.enabled")}
                  checked={enabled}
                  onCheckedChange={setEnabled}
                />
              </Field>
            </CollapsibleCard>
          </div>
        </div>

        {/* Full-bleed sticky bar: the negative margins cancel AppShell's main padding
            (px-4 sm:px-6 lg:px-10 / py-6 lg:py-8 in app-shell.tsx) so the bar spans the
            viewport width and, via -mb-*, also sits flush at the viewport bottom once
            the page end returns it to flow. Keep both in sync if the shell padding changes. */}
        <div className="sticky bottom-0 z-10 -mx-4 -mb-6 flex h-16 items-center border-t border-border/60 bg-background/95 px-4 backdrop-blur sm:-mx-6 sm:px-6 lg:-mx-10 lg:-mb-8 lg:px-10">
          {testOutcome || testError ? (
            <div
              role="status"
              className="pointer-events-none absolute inset-x-4 bottom-full mb-2 min-w-0 sm:inset-x-6 lg:pointer-events-auto lg:static lg:mb-0 lg:mr-2 lg:flex-1 lg:pl-[264px]"
            >
              {testError ? (
                <p
                  className="line-clamp-2 w-fit max-w-full rounded-lg border border-border bg-card px-3 py-1.5 text-sm text-destructive shadow-sm lg:truncate lg:border-0 lg:bg-transparent lg:px-0 lg:py-0 lg:shadow-none"
                  title={testError}
                >
                  {testError}
                </p>
              ) : testOutcome ? (
                <p className="line-clamp-2 w-fit max-w-full rounded-lg border border-border bg-card px-3 py-1.5 text-sm shadow-sm lg:truncate lg:border-0 lg:bg-transparent lg:px-0 lg:py-0 lg:shadow-none">
                  <span
                    className={
                      testOutcome.ok
                        ? "font-medium text-emerald-700 dark:text-emerald-400"
                        : "font-medium text-destructive"
                    }
                  >
                    {testOutcome.ok ? t("monitors.testPassed") : t("monitors.testFailed")}
                  </span>
                  {testOutcome.statusCode !== undefined ? (
                    <span className="text-muted-foreground"> · HTTP {testOutcome.statusCode}</span>
                  ) : null}
                  {testOutcome.latencyMs > 0 ? (
                    <span className="text-muted-foreground"> · {formatLatency(testOutcome.latencyMs)}</span>
                  ) : null}
                  {testOutcome.message ? <span className="text-muted-foreground"> · {testOutcome.message}</span> : null}
                  {testOutcome.warning ? (
                    <span className="text-amber-700 dark:text-amber-400"> · {testOutcome.warning}</span>
                  ) : null}
                </p>
              ) : null}
            </div>
          ) : null}
          <div className={cn("flex flex-1 items-center gap-2", !testOutcome && !testError && "lg:pl-[264px]")}>
            {kind !== "push" ? (
              <Button
                type="button"
                variant="outline"
                className="mr-auto"
                title={t("monitors.testCheckHint")}
                disabled={testing || submitting}
                onClick={() => void runTest()}
              >
                {testing ? <LoaderCircle className="animate-spin" /> : <FlaskConical />}
                {testing ? t("monitors.testing") : t("monitors.testCheck")}
              </Button>
            ) : null}
            <Button
              type="button"
              variant="outline"
              className={kind === "push" ? "ml-auto" : undefined}
              disabled={submitting}
              onClick={requestClose}
            >
              {t("action.cancel")}
            </Button>
            <Button type="submit" disabled={submitting}>
              {submitting ? (
                <>
                  <LoaderCircle className="animate-spin" />
                  {t("action.save")}
                </>
              ) : monitor ? (
                t("action.save")
              ) : (
                t("monitors.new")
              )}
            </Button>
          </div>
        </div>
      </form>
      <DiscardChangesDialog
        open={dirtyForm.confirmOpen}
        onConfirm={dirtyForm.confirmDiscard}
        onCancel={dirtyForm.cancelDiscard}
      />
      <ConfirmActionDialog
        open={lowIntervalConfirmOpen}
        onCancel={() => setLowIntervalConfirmOpen(false)}
        title={t("monitors.lowIntervalConfirmTitle")}
        description={t("monitors.lowIntervalWarning")}
        confirmLabel={t("action.confirm")}
        onConfirm={confirmLowInterval}
      />
    </>
  );
}
