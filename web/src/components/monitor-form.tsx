import { useEffect, useMemo, useState, type FormEvent } from "react";
import {
  Field,
  FieldLabel,
  FieldDescription,
  FieldError as FieldErrorMessage,
  FieldContent,
} from "@/components/ui/field";
import { SchemaForm } from "@/components/schema-form";
import { CheckList } from "@/components/check-list";
import { DiscardChangesDialog, useDirtyClose } from "@/components/dirty-close-dialog";
import { RouteLink } from "@/components/route-link";
import { KindIcon } from "@/components/kind-icon";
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
import {
  buildConfig,
  fieldsFromSchema,
  validateFields,
  valuesFromConfig,
  type FieldError,
  type FormValues,
} from "@/lib/schema-form";
import { localizeSchema } from "@/lib/plugin-i18n";
import type { Monitor, MonitorInput, MonitorKind } from "@/lib/types";
import { useChannelsQuery } from "@/lib/queries/channels";
import { usePluginQuery, usePluginsQuery } from "@/lib/queries/plugins";
import { useProbesQuery } from "@/lib/queries/settings";
import { useI18n } from "@/lib/use-i18n";
import { parseBoundedInteger } from "@/lib/form-validation";
import { monitorKindLabel } from "@/lib/kind-label";
import { errorMessage, parseTags } from "@/lib/utils";
import { toast } from "sonner";

const KINDS: MonitorKind[] = ["http", "tcp", "icmp", "dns", "push", "plugin"];
// Radix Select reserves the empty string, so "nothing chosen" needs its own sentinel value.
const NO_PLUGIN = "none";

function quorumOf(policy: string | undefined): number | undefined {
  const match = /^quorum:(\d+)$/.exec(policy ?? "");
  return match ? Number(match[1]) : undefined;
}

function NumberField({
  id,
  label,
  value,
  min,
  onChange,
  invalid,
  description,
}: {
  id: string;
  label: string;
  value: string;
  min: number;
  onChange: (value: string) => void;
  invalid?: boolean;
  description?: string;
}) {
  const { t } = useI18n();
  return (
    <Field data-invalid={invalid || undefined}>
      <FieldLabel htmlFor={id} required>
        {label}
      </FieldLabel>
      <Input
        id={id}
        type="number"
        inputMode="numeric"
        min={min}
        value={value}
        aria-invalid={invalid || undefined}
        onChange={(event) => onChange(event.target.value)}
        required
      />
      {invalid ? (
        <FieldErrorMessage>{t("monitors.invalidNumber")}</FieldErrorMessage>
      ) : description ? (
        <FieldDescription>{description}</FieldDescription>
      ) : null}
    </Field>
  );
}

export function MonitorForm({
  open,
  onOpenChange,
  monitor,
  presetKind,
  onSaved,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  monitor?: Monitor;
  /** Pre-selects the type when creating a monitor; ignored when editing. */
  presetKind?: MonitorKind;
  onSaved: () => void;
}) {
  const { t, locale } = useI18n();
  const [name, setName] = useState(monitor?.name ?? "");
  const [kind, setKind] = useState<MonitorKind>(monitor?.kind ?? presetKind ?? "http");
  const [pluginId, setPluginId] = useState(monitor?.pluginId ?? NO_PLUGIN);
  const [target, setTarget] = useState(monitor?.target ?? "");
  const [intervalSec, setIntervalSec] = useState(String(monitor?.intervalSec ?? 60));
  const [timeoutSec, setTimeoutSec] = useState(String(monitor?.timeoutSec ?? 10));
  const [retries, setRetries] = useState(String(monitor?.retries ?? 2));
  const [retryIntervalSec, setRetryIntervalSec] = useState(String(monitor?.retryIntervalSec ?? 30));
  const [remindAfterMin, setRemindAfterMin] = useState(String(monitor?.remindAfterMin ?? 0));
  const [policy, setPolicy] = useState(monitor?.probePolicy ?? "any");
  const [quorum, setQuorum] = useState(String(quorumOf(monitor?.probePolicy) ?? 2));
  const [tagsText, setTagsText] = useState((monitor?.tags ?? []).join(", "));
  const [probeIds, setProbeIds] = useState<string[]>(monitor?.probeIds ?? ["local"]);
  const [channelIds, setChannelIds] = useState<number[]>(monitor?.channelIds ?? []);
  const [enabled, setEnabled] = useState(monitor?.enabled ?? true);
  const [configValues, setConfigValues] = useState<FormValues>({});
  const [configErrors, setConfigErrors] = useState<Record<string, FieldError>>({});
  const [error, setError] = useState<unknown>(null);
  const [submitting, setSubmitting] = useState(false);
  const [numericErrors, setNumericErrors] = useState<Record<string, boolean>>({});
  const [configBaseline, setConfigBaseline] = useState<string | null>(null);
  // Snapshot of the fields as first rendered; anything beyond it is unsaved work.
  const [mainBaseline] = useState(() =>
    JSON.stringify({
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
      tagsText,
      probeIds,
      channelIds,
      enabled,
    }),
  );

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

  const fields = useMemo(() => fieldsFromSchema(schema, monitor?.secrets), [schema, monitor?.secrets]);

  useEffect(() => {
    const values = valuesFromConfig(fields, monitor?.config);
    setConfigValues(values);
    setConfigBaseline(JSON.stringify(values));
    setConfigErrors({});
  }, [fields, monitor]);

  const channels = channelsQuery.data ?? [];
  const probes = probesQuery.data ?? [];
  const checkPlugins = (pluginsQuery.data ?? []).filter((plugin) => plugin.kind === "check" && plugin.enabled);

  const probeOptions = [
    { value: "local", label: "local" },
    ...probes.map((probe) => ({ value: probe.id, label: `${probe.name} · ${probe.location}` })),
  ];
  const channelOptions = channels.map((channel) => ({ value: String(channel.id), label: channel.name }));

  const currentMain = JSON.stringify({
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
    tagsText,
    probeIds,
    channelIds,
    enabled,
  });
  const dirty =
    currentMain !== mainBaseline || (configBaseline !== null && JSON.stringify(configValues) !== configBaseline);
  const dirtyClose = useDirtyClose(dirty, () => onOpenChange(false));
  const requestClose = () => {
    if (!submitting) dirtyClose.requestClose();
  };
  const targetPlaceholder =
    kind === "http"
      ? t("monitors.targetPlaceholder.http")
      : kind === "tcp"
        ? t("monitors.targetPlaceholder.tcp")
        : kind === "push"
          ? t("monitors.targetPlaceholder.push")
          : t("monitors.targetPlaceholder.host");

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const errors = validateFields(fields, configValues);
    setConfigErrors(errors);
    if (Object.keys(errors).length > 0) return;

    const parsedNumbers = {
      intervalSec: parseBoundedInteger(intervalSec, 1),
      timeoutSec: parseBoundedInteger(timeoutSec, 1),
      retries: parseBoundedInteger(retries, 0),
      retryIntervalSec: parseBoundedInteger(retryIntervalSec, 1),
      remindAfterMin: parseBoundedInteger(remindAfterMin, 0),
      quorum: policy === "quorum" ? parseBoundedInteger(quorum, 2) : 2,
    };
    const invalid = Object.fromEntries(
      Object.entries(parsedNumbers)
        .filter(([, value]) => value === null)
        .map(([key]) => [key, true]),
    );
    setNumericErrors(invalid);
    if (Object.keys(invalid).length > 0) return;

    setSubmitting(true);
    setError(null);
    const input: MonitorInput = {
      name,
      kind,
      pluginId: kind === "plugin" && pluginId !== NO_PLUGIN ? pluginId : undefined,
      target,
      // Unknown keys from an earlier plugin version survive an edit that no longer renders them.
      config: { ...monitor?.config, ...buildConfig(fields, configValues) },
      intervalSec: parsedNumbers.intervalSec as number,
      timeoutSec: parsedNumbers.timeoutSec as number,
      retries: parsedNumbers.retries as number,
      retryIntervalSec: parsedNumbers.retryIntervalSec as number,
      remindAfterMin: parsedNumbers.remindAfterMin as number,
      probePolicy: policy === "quorum" ? `quorum:${parsedNumbers.quorum}` : policy,
      channelIds,
      probeIds,
      tags: parseTags(tagsText),
      enabled,
    };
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
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{monitor ? t("monitors.edit") : t("monitors.new")}</DialogTitle>
            <DialogDescription>{t("monitors.subtitle")}</DialogDescription>
          </DialogHeader>
          <form className="grid min-h-0 grid-rows-[minmax(0,1fr)_auto]" onSubmit={submit}>
            <div className="flex flex-col gap-3 px-4 py-3">
              {error ? <ErrorBlock error={errorMessage(error)} /> : null}
              <div className="grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="monitor-name" required>
                    {t("monitors.name")}
                  </FieldLabel>
                  <Input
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
                      {KINDS.map((option) => (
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
                <Field>
                  <FieldLabel htmlFor="monitor-plugin" required>
                    {t("monitors.plugin")}
                  </FieldLabel>
                  <Select value={pluginId} onValueChange={(value) => value && setPluginId(value)}>
                    <SelectTrigger id="monitor-plugin" aria-invalid={pluginId === NO_PLUGIN || undefined}>
                      {pluginId === NO_PLUGIN ? (
                        <span className="text-muted-foreground">{t("monitors.selectPlugin")}</span>
                      ) : (
                        pluginId
                      )}
                    </SelectTrigger>
                    <SelectContent>
                      {checkPlugins.map((plugin) => (
                        <SelectItem key={plugin.id} value={plugin.id}>
                          {plugin.id}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {checkPlugins.length === 0 ? (
                    <FieldDescription>
                      {t("monitors.noCheckPlugins")}{" "}
                      <RouteLink route={{ name: "plugins" }} className="underline underline-offset-2">
                        {t("monitors.goPlugins")}
                      </RouteLink>
                    </FieldDescription>
                  ) : null}
                </Field>
              ) : null}

              <Field>
                <FieldLabel htmlFor="monitor-target" required={kind !== "push"}>
                  {t("monitors.target")}
                </FieldLabel>
                <Input
                  id="monitor-target"
                  className="font-mono"
                  placeholder={targetPlaceholder}
                  value={target}
                  onChange={(event) => setTarget(event.target.value)}
                  required={kind !== "push"}
                />
                <FieldDescription>{t("monitors.targetHint")}</FieldDescription>
              </Field>

              <div className="grid gap-3 sm:grid-cols-3">
                <NumberField
                  id="monitor-interval"
                  label={t("monitors.interval")}
                  value={intervalSec}
                  min={1}
                  invalid={numericErrors.intervalSec}
                  onChange={setIntervalSec}
                />
                <NumberField
                  id="monitor-timeout"
                  label={t("monitors.timeout")}
                  value={timeoutSec}
                  min={1}
                  invalid={numericErrors.timeoutSec}
                  onChange={setTimeoutSec}
                />
                <NumberField
                  id="monitor-retries"
                  label={t("monitors.retries")}
                  value={retries}
                  min={0}
                  invalid={numericErrors.retries}
                  onChange={setRetries}
                />
                <NumberField
                  id="monitor-retry-interval"
                  label={t("monitors.retryInterval")}
                  value={retryIntervalSec}
                  min={1}
                  invalid={numericErrors.retryIntervalSec}
                  onChange={setRetryIntervalSec}
                />
                <NumberField
                  id="monitor-remind"
                  label={t("monitors.remindAfter")}
                  value={remindAfterMin}
                  min={0}
                  invalid={numericErrors.remindAfterMin}
                  description={t("monitors.remindAfterHint")}
                  onChange={setRemindAfterMin}
                />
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
                        aria-label={t("monitors.policyQuorumCount")}
                        className="w-20"
                        type="number"
                        inputMode="numeric"
                        min={2}
                        placeholder="2"
                        aria-invalid={numericErrors.quorum || undefined}
                        value={quorum}
                        onChange={(event) => setQuorum(event.target.value)}
                      />
                      {numericErrors.quorum ? (
                        <FieldErrorMessage>{t("monitors.invalidNumber")}</FieldErrorMessage>
                      ) : null}
                    </div>
                  ) : null}
                  <FieldDescription>{t("monitors.probePolicyHint")}</FieldDescription>
                </Field>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel>{t("monitors.probes")}</FieldLabel>
                  <CheckList
                    options={probeOptions}
                    selected={probeIds}
                    emptyMessage={t("state.empty")}
                    onToggle={(value) =>
                      setProbeIds((current) =>
                        current.includes(value) ? current.filter((item) => item !== value) : [...current, value],
                      )
                    }
                  />
                  <FieldDescription>{t("monitors.probesHint")}</FieldDescription>
                </Field>
                <Field>
                  <FieldLabel>{t("monitors.channels")}</FieldLabel>
                  <CheckList
                    options={channelOptions}
                    selected={channelIds.map(String)}
                    emptyMessage={t("channels.noChannels")}
                    onToggle={(value) =>
                      setChannelIds((current) =>
                        current.includes(Number(value))
                          ? current.filter((item) => item !== Number(value))
                          : [...current, Number(value)],
                      )
                    }
                  />
                  <FieldDescription>{t("monitors.channelsHint")}</FieldDescription>
                </Field>
              </div>

              <Field>
                <FieldLabel htmlFor="monitor-tags">{t("monitors.tags")}</FieldLabel>
                <Input
                  id="monitor-tags"
                  placeholder={t("monitors.tagsPlaceholder")}
                  value={tagsText}
                  onChange={(event) => setTagsText(event.target.value)}
                />
                <FieldDescription>{t("monitors.tagsHint")}</FieldDescription>
              </Field>

              {fields.length > 0 ? (
                <div className="space-y-2">
                  <h4 className="text-xs font-medium">{t("monitors.config")}</h4>
                  <SchemaForm
                    fields={fields}
                    values={configValues}
                    errors={configErrors}
                    idPrefix="monitor-config"
                    onChange={(path, value) => setConfigValues((current) => ({ ...current, [path]: value }))}
                  />
                </div>
              ) : null}

              <Field orientation="horizontal">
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
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" disabled={submitting} onClick={requestClose}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={submitting}>
                {t("action.save")}
              </Button>
            </DialogFooter>
          </form>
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
