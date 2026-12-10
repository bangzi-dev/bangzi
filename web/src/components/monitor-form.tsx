import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Field, FieldLabel, FieldDescription } from "@/components/ui/field";
import { SchemaForm } from "@/components/schema-form";
import { ErrorBlock } from "@/components/states";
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
import { errorMessage, parseTags } from "@/lib/utils";
import { toast } from "sonner";

const KINDS: MonitorKind[] = ["http", "tcp", "icmp", "dns", "push", "plugin"];
// Radix Select reserves the empty string, so "nothing chosen" needs its own sentinel value.
const NO_PLUGIN = "none";

type Option = { value: string; label: string };

function CheckList({
  options,
  selected,
  onToggle,
  empty,
}: {
  options: Option[];
  selected: string[];
  onToggle: (value: string) => void;
  empty: string;
}) {
  if (options.length === 0) return <p className="text-xs text-muted-foreground">{empty}</p>;
  return (
    <div className="max-h-36 overflow-y-auto rounded-md border border-border p-1">
      {options.map((option) => (
        <label
          key={option.value}
          className="flex cursor-pointer items-center gap-2 rounded-sm px-1.5 py-1 text-xs hover:bg-accent"
        >
          <Checkbox checked={selected.includes(option.value)} onCheckedChange={() => onToggle(option.value)} />
          <span className="truncate">{option.label}</span>
        </label>
      ))}
    </div>
  );
}

function quorumOf(policy: string | undefined): number | undefined {
  const match = /^quorum:(\d+)$/.exec(policy ?? "");
  return match ? Number(match[1]) : undefined;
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
    setConfigValues(valuesFromConfig(fields, monitor?.config));
    setConfigErrors({});
  }, [fields, monitor]);

  const channels = channelsQuery.data ?? [];
  const probes = probesQuery.data ?? [];
  const checkPlugins = (pluginsQuery.data ?? []).filter((plugin) => plugin.kind === "check" && plugin.enabled);

  const probeOptions: Option[] = [
    { value: "local", label: "local" },
    ...probes.map((probe) => ({ value: probe.id, label: `${probe.name} · ${probe.location}` })),
  ];
  const channelOptions: Option[] = channels.map((channel) => ({ value: String(channel.id), label: channel.name }));

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const errors = validateFields(fields, configValues);
    setConfigErrors(errors);
    if (Object.keys(errors).length > 0) return;

    setSubmitting(true);
    setError(null);
    const input: MonitorInput = {
      name,
      kind,
      pluginId: kind === "plugin" && pluginId !== NO_PLUGIN ? pluginId : undefined,
      target,
      // Unknown keys from an earlier plugin version survive an edit that no longer renders them.
      config: { ...monitor?.config, ...buildConfig(fields, configValues) },
      intervalSec: Number(intervalSec),
      timeoutSec: Number(timeoutSec),
      retries: Number(retries),
      retryIntervalSec: Number(retryIntervalSec),
      remindAfterMin: Number(remindAfterMin),
      probePolicy: policy === "quorum" ? `quorum:${Number(quorum)}` : policy,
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
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{monitor ? t("monitors.edit") : t("monitors.new")}</DialogTitle>
          <DialogDescription>{t("monitors.subtitle")}</DialogDescription>
        </DialogHeader>
        <form className="grid min-h-0 grid-rows-[minmax(0,1fr)_auto]" onSubmit={submit}>
          <div className="flex flex-col gap-3 overflow-y-auto px-4 py-3">
            {error ? <ErrorBlock error={errorMessage(error)} /> : null}
            <div className="grid gap-3 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="monitor-name">{t("monitors.name")}</FieldLabel>
                <Input id="monitor-name" value={name} onChange={(event) => setName(event.target.value)} required />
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
                        {option}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </div>

            {kind === "plugin" ? (
              <Field>
                <FieldLabel htmlFor="monitor-plugin">{t("monitors.plugin")}</FieldLabel>
                <Select value={pluginId} onValueChange={(value) => value && setPluginId(value)}>
                  <SelectTrigger id="monitor-plugin">
                    <SelectValue placeholder={t("monitors.selectPlugin")} />
                  </SelectTrigger>
                  <SelectContent>
                    {checkPlugins.map((plugin) => (
                      <SelectItem key={plugin.id} value={plugin.id}>
                        {plugin.id}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>

                {checkPlugins.length === 0 ? <FieldDescription>{t("monitors.noCheckPlugins")}</FieldDescription> : null}
              </Field>
            ) : null}

            <Field>
              <FieldLabel htmlFor="monitor-target">{t("monitors.target")}</FieldLabel>
              <Input
                id="monitor-target"
                className="font-mono"
                value={target}
                onChange={(event) => setTarget(event.target.value)}
                required
              />

              <FieldDescription>{t("monitors.targetHint")}</FieldDescription>
            </Field>

            <div className="grid gap-3 sm:grid-cols-4">
              <Field>
                <FieldLabel htmlFor="monitor-interval">{t("monitors.interval")}</FieldLabel>
                <Input
                  id="monitor-interval"
                  type="number"
                  min={1}
                  value={intervalSec}
                  onChange={(event) => setIntervalSec(event.target.value)}
                  required
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="monitor-timeout">{t("monitors.timeout")}</FieldLabel>
                <Input
                  id="monitor-timeout"
                  type="number"
                  min={1}
                  value={timeoutSec}
                  onChange={(event) => setTimeoutSec(event.target.value)}
                  required
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="monitor-retries">{t("monitors.retries")}</FieldLabel>
                <Input
                  id="monitor-retries"
                  type="number"
                  min={0}
                  value={retries}
                  onChange={(event) => setRetries(event.target.value)}
                  required
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="monitor-retry-interval">{t("monitors.retryInterval")}</FieldLabel>
                <Input
                  id="monitor-retry-interval"
                  type="number"
                  min={1}
                  value={retryIntervalSec}
                  onChange={(event) => setRetryIntervalSec(event.target.value)}
                  required
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="monitor-remind">{t("monitors.remindAfter")}</FieldLabel>
                <Input
                  id="monitor-remind"
                  type="number"
                  min={0}
                  value={remindAfterMin}
                  onChange={(event) => setRemindAfterMin(event.target.value)}
                  required
                />
                <FieldDescription>{t("monitors.remindAfterHint")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="monitor-policy">{t("monitors.probePolicy")}</FieldLabel>
                <div className="flex items-center gap-2">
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
                    <Input
                      aria-label={t("monitors.policyQuorumCount")}
                      className="w-20"
                      type="number"
                      min={2}
                      value={quorum}
                      onChange={(event) => setQuorum(event.target.value)}
                    />
                  ) : null}
                </div>
                <FieldDescription>{t("monitors.probePolicyHint")}</FieldDescription>
              </Field>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <Field>
                <FieldLabel>{t("monitors.probes")}</FieldLabel>
                <CheckList
                  options={probeOptions}
                  selected={probeIds}
                  empty={t("state.empty")}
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
                  empty={t("channels.noChannels")}
                  onToggle={(value) =>
                    setChannelIds((current) =>
                      current.includes(Number(value))
                        ? current.filter((item) => item !== Number(value))
                        : [...current, Number(value)],
                    )
                  }
                />
              </Field>
            </div>

            <Field>
              <FieldLabel htmlFor="monitor-tags">{t("monitors.tags")}</FieldLabel>
              <Input id="monitor-tags" value={tagsText} onChange={(event) => setTagsText(event.target.value)} />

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

            <div className="flex items-center justify-between gap-3">
              <span className="text-xs font-medium">{t("monitors.enabled")}</span>
              <Switch checked={enabled} onCheckedChange={setEnabled} />
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("action.cancel")}
            </Button>
            <Button type="submit" disabled={submitting}>
              {t("action.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
