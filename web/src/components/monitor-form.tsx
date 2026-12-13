import { useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";
import { FlaskConical, LoaderCircle } from "lucide-react";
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { api } from "@/lib/api";
import { monitorConfigSchema } from "@/lib/monitor-schemas";
import { localizeSchema } from "@/lib/plugin-i18n";
import type { CheckOutcome, Monitor, MonitorInput, MonitorKind } from "@/lib/types";
import { useChannelsQuery } from "@/lib/queries/channels";
import { usePluginQuery, usePluginsQuery } from "@/lib/queries/plugins";
import { useProbesQuery } from "@/lib/queries/probes";
import { useI18n } from "@/lib/use-i18n";
import { parseBoundedInteger } from "@/lib/form-validation";
import { formatDuration, formatLatency } from "@/lib/format";
import { MONITOR_KINDS, NO_PLUGIN, monitorKindLabel } from "@/lib/kind-label";
import { errorMessage, parseTags, toggleValue } from "@/lib/utils";
import { toast } from "sonner";

function quorumOf(policy: string | undefined): number | undefined {
  const match = /^quorum:(\d+)$/.exec(policy ?? "");
  return match ? Number(match[1]) : undefined;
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

function FormSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-3">
      <h3 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">{title}</h3>
      {children}
    </section>
  );
}

export function MonitorForm({
  open,
  onOpenChange,
  monitor,
  cloneFrom,
  presetKind,
  onSaved,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  monitor?: Monitor;
  /** Seeds a new monitor from an existing one's settings (without its secrets or push token). */
  cloneFrom?: Monitor;
  /** Pre-selects the type when creating a monitor; ignored when editing. */
  presetKind?: MonitorKind;
  onSaved: () => void;
}) {
  const { t, locale } = useI18n();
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
  const [policy, setPolicy] = useState(source?.probePolicy ?? "any");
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
  // A sub-20s interval the user touched this time opening the dialog asks
  // once before saving; an untouched stored short interval does not nag.
  const lowIntervalEdited = useRef(false);
  const lowIntervalConfirmed = useRef(false);
  useEffect(() => {
    if (open) {
      lowIntervalEdited.current = false;
      lowIntervalConfirmed.current = false;
    }
  }, [open]);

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
  const dirtyForm = useDirtyForm(formState, submitting, () => onOpenChange(false), pluginForm.configDirty);
  const requestClose = dirtyForm.requestClose;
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
    // With retries at 0 the retry-interval field is disabled, so its value
    // must not block the save; the payload falls back to the interval below.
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
      if (monitor) await api.updateMonitor(monitor.id, input);
      else await api.createMonitor(input);
      toast(monitor ? t("monitors.updated") : t("monitors.created"));
      onSaved();
      onOpenChange(false);
    } catch (cause) {
      setError(cause);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (!next) requestClose();
        }}
      >
        <DialogContent className="flex max-h-[90dvh] flex-col overflow-hidden sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{monitor ? t("monitors.edit") : t("monitors.new")}</DialogTitle>
            <DialogDescription>{t("monitors.subtitle")}</DialogDescription>
          </DialogHeader>
          <form id="monitor-form" className="flex min-h-0 flex-1 flex-col" onSubmit={submit}>
            <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-x-hidden overflow-y-auto px-1 pb-6">
              {error ? (
                <div ref={errorRef}>
                  <ErrorBlock error={errorMessage(error, () => t("state.networkError"))} />
                </div>
              ) : null}
              <FormSection title={t("monitors.sectionBasic")}>
                <div className="grid gap-3 sm:grid-cols-2">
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
                    <FieldLabel htmlFor="monitor-kind">{t("monitors.kind")}</FieldLabel>
                    <Select value={kind} onValueChange={(value) => setKind(value as MonitorKind)}>
                      <SelectTrigger id="monitor-kind">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {MONITOR_KINDS.map((option) => (
                          <SelectItem key={option} value={option}>
                            <span className="flex items-center gap-2">
                              <KindIcon kind={option} />
                              {monitorKindLabel(t, option)}
                            </span>
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                </div>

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
                <FormSection title={t("monitors.config")}>
                  <SchemaForm
                    fields={pluginForm.fields}
                    values={pluginForm.values}
                    errors={pluginForm.errors}
                    idPrefix="monitor-config"
                    onChange={pluginForm.onChange}
                  />
                </FormSection>
              ) : null}

              <FormSection title={t("monitors.sectionTiming")}>
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                  <DurationField
                    id="monitor-interval"
                    label={t("monitors.interval")}
                    value={intervalSec}
                    invalid={numericErrors.intervalSec}
                    warning={lowIntervalWarning}
                    description={rangeDescription(INTERVAL_MIN_SEC, INTERVAL_MAX_SEC)}
                    presets={[60, 300, 1800, 3600, 86400].map((seconds) => ({ seconds }))}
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
                    presets={[10, 30, 60, 300].map((seconds) => ({ seconds }))}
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
                  <DurationField
                    id="monitor-retry-interval"
                    label={t("monitors.retryInterval")}
                    value={retryIntervalSec}
                    invalid={numericErrors.retryIntervalSec}
                    warning={retryLowWarning}
                    disabled={retryDisabled}
                    description={
                      retryDisabled
                        ? t("monitors.retryIntervalDisabledHint")
                        : rangeDescription(RETRY_INTERVAL_MIN_SEC, INTERVAL_MAX_SEC)
                    }
                    presets={[30, 60, 300]
                      .filter((seconds) => seconds <= (intervalTotal ?? INTERVAL_MAX_SEC))
                      .map((seconds) => ({ seconds }))}
                    onChange={handleRetryIntervalChange}
                  />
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
                    className="col-span-2 sm:col-span-1"
                    onChange={(seconds) => setRemindAfterMin(seconds === "" ? "" : String(Number(seconds) / 60))}
                  />
                  <Field className="col-span-2 sm:col-span-1">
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
                        {numericErrors.quorum ? (
                          <FieldErrorMessage>{t("monitors.invalidNumber")}</FieldErrorMessage>
                        ) : null}
                      </div>
                    ) : null}
                    <FieldDescription>{policyPreview}</FieldDescription>
                  </Field>
                </div>
              </FormSection>

              <FormSection title={t("monitors.sectionDelivery")}>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field>
                    <FieldLabel>{t("monitors.probes")}</FieldLabel>
                    <CheckList
                      options={probeOptions}
                      selected={probeIds}
                      emptyMessage={t("state.empty")}
                      onToggle={(value) => setProbeIds((current) => toggleValue(current, value))}
                    />
                    <FieldDescription>{t("monitors.probesHint")}</FieldDescription>
                  </Field>
                  <Field>
                    <FieldLabel>{t("monitors.channels")}</FieldLabel>
                    <CheckList
                      options={channelOptions}
                      selected={channelIds.map(String)}
                      emptyMessage={t("channels.noChannels")}
                      onToggle={(value) => setChannelIds((current) => toggleValue(current, Number(value)))}
                    />
                    <FieldDescription>{t("monitors.channelsHint")}</FieldDescription>
                  </Field>
                </div>
              </FormSection>

              <FormSection title={t("monitors.sectionOther")}>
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
              </FormSection>
            </div>
            {testOutcome || testError ? (
              <div className="border-t px-1 pt-3 pb-3" role="status">
                {testError ? (
                  <p className="text-sm text-destructive">{testError}</p>
                ) : testOutcome ? (
                  <p className="text-sm">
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
                    {testOutcome.message ? (
                      <span className="text-muted-foreground"> · {testOutcome.message}</span>
                    ) : null}
                    {testOutcome.warning ? (
                      <span className="text-amber-700 dark:text-amber-400"> · {testOutcome.warning}</span>
                    ) : null}
                  </p>
                ) : null}
              </div>
            ) : null}
            <DialogFooter>
              {kind !== "push" ? (
                <Button
                  type="button"
                  variant="outline"
                  className="w-full sm:mr-auto sm:w-auto"
                  title={t("monitors.testCheckHint")}
                  disabled={testing || submitting}
                  onClick={() => void runTest()}
                >
                  {testing ? <LoaderCircle className="animate-spin" /> : <FlaskConical />}
                  {testing ? t("monitors.testing") : t("monitors.testCheck")}
                </Button>
              ) : null}
              <Button type="button" variant="outline" disabled={submitting} onClick={requestClose}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={submitting}>
                {submitting ? (
                  <>
                    <LoaderCircle className="animate-spin" />
                    {t("action.save")}
                  </>
                ) : (
                  t("action.save")
                )}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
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
