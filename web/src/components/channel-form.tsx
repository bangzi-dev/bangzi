import { Plus, Send, X } from "lucide-react";
import { useEffect, useMemo, useState, type FormEvent } from "react";
import {
  Field,
  FieldLabel,
  FieldDescription,
  FieldContent,
  FieldError as FieldErrorMessage,
} from "@/components/ui/field";
import { DiscardChangesDialog, useDirtyClose } from "@/components/dirty-close-dialog";
import { RouteLink } from "@/components/route-link";
import { SchemaForm } from "@/components/schema-form";
import { ErrorBlock, LoadingBlock } from "@/components/states";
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
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { validateHeaderRows } from "@/lib/form-validation";
import {
  buildConfig,
  fieldsFromSchema,
  validateFields,
  valuesFromConfig,
  type FieldError,
  type FormValues,
} from "@/lib/schema-form";
import { localizeSchema } from "@/lib/plugin-i18n";
import type { Channel, ChannelInput, ChannelType } from "@/lib/types";
import { usePluginQuery, usePluginsQuery } from "@/lib/queries/plugins";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";
import { DANGER_ACTION } from "@/lib/styles";

const METHODS = ["POST", "PUT", "PATCH", "GET"];
// Radix Select reserves the empty string, so "nothing chosen" needs its own sentinel value.
const NO_PLUGIN = "none";

type HeaderRow = { key: string; value: string };

function toHeaderRows(value: unknown): HeaderRow[] {
  if (typeof value !== "object" || value === null) return [];
  return Object.entries(value as Record<string, unknown>).map(([key, item]) => ({ key, value: String(item ?? "") }));
}

export function ChannelForm({
  open,
  onOpenChange,
  channel,
  onSaved,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  channel?: Channel;
  onSaved: () => void;
}) {
  const { t, locale } = useI18n();
  const [name, setName] = useState(channel?.name ?? "");
  const [type, setType] = useState<ChannelType>(channel?.type ?? "webhook");
  const [pluginId, setPluginId] = useState(channel?.pluginId ?? NO_PLUGIN);
  const [enabled, setEnabled] = useState(channel?.enabled ?? true);
  const [url, setUrl] = useState(String(channel?.config.url ?? ""));
  const [method, setMethod] = useState(String(channel?.config.method ?? "POST"));
  const [headers, setHeaders] = useState<HeaderRow[]>(toHeaderRows(channel?.config.headers));
  const [bodyTemplate, setBodyTemplate] = useState(String(channel?.config.bodyTemplate ?? ""));
  const [pluginValues, setPluginValues] = useState<FormValues>({});
  const [pluginErrors, setPluginErrors] = useState<Record<string, FieldError>>({});
  const [error, setError] = useState<unknown>(null);
  const [submitting, setSubmitting] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; message: string } | null>(null);
  const [pluginRequiredError, setPluginRequiredError] = useState(false);
  const [pluginBaseline, setPluginBaseline] = useState<string | null>(null);
  const [mainBaseline] = useState(() =>
    JSON.stringify({ name, type, pluginId, enabled, url, method, headers, bodyTemplate }),
  );

  const plugins = usePluginsQuery();
  const notifiers = (plugins.data ?? []).filter((plugin) => plugin.kind === "notifier" && plugin.enabled);
  const pluginDetail = usePluginQuery(type === "plugin" && pluginId !== NO_PLUGIN ? pluginId : null);

  const schema =
    type === "plugin" ? (pluginDetail.data?.configSchema ?? pluginDetail.data?.manifest.configSchema) : undefined;
  // The plugin's own table localizes the form labels; the path that did not
  // change is why an untranslated plugin renders exactly as before.
  const fields = useMemo(
    () => fieldsFromSchema(localizeSchema(schema, pluginDetail.data?.manifest.i18n, locale), channel?.secrets),
    [schema, pluginDetail.data, locale, channel?.secrets],
  );

  useEffect(() => {
    const values = valuesFromConfig(fields, channel?.config);
    setPluginValues(values);
    setPluginBaseline(JSON.stringify(values));
    setPluginErrors({});
  }, [fields, channel]);

  const headerValidation = useMemo(() => validateHeaderRows(headers), [headers]);
  const currentMain = JSON.stringify({ name, type, pluginId, enabled, url, method, headers, bodyTemplate });
  const dirty =
    currentMain !== mainBaseline || (pluginBaseline !== null && JSON.stringify(pluginValues) !== pluginBaseline);
  const dirtyClose = useDirtyClose(dirty, () => onOpenChange(false));
  const requestClose = () => {
    if (!submitting) dirtyClose.requestClose();
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (type === "plugin" && pluginId === NO_PLUGIN) {
      setPluginRequiredError(true);
      return;
    }
    setPluginRequiredError(false);
    if (type === "webhook" && !headerValidation.isValid) return;
    const errors = type === "plugin" ? validateFields(fields, pluginValues) : {};
    setPluginErrors(errors);
    if (Object.keys(errors).length > 0) return;

    const config =
      type === "webhook"
        ? {
            url,
            method,
            headers: Object.fromEntries(
              headers.filter((row) => row.key.trim() !== "").map((row) => [row.key.trim(), row.value]),
            ),
            bodyTemplate,
          }
        : { ...channel?.config, ...buildConfig(fields, pluginValues) };

    const input: ChannelInput = {
      name,
      type,
      pluginId: type === "plugin" && pluginId !== NO_PLUGIN ? pluginId : undefined,
      config,
      enabled,
    };

    setSubmitting(true);
    setError(null);
    try {
      if (channel) await api.updateChannel(channel.id, input);
      else await api.createChannel(input);
      toast(channel ? t("channels.updated") : t("channels.created"));
      onSaved();
      onOpenChange(false);
    } catch (cause) {
      setError(cause);
    } finally {
      setSubmitting(false);
    }
  };

  const sendTest = async () => {
    if (!channel) return;
    setSubmitting(true);
    setTestResult(null);
    try {
      setTestResult(await api.testChannel(channel.id));
    } catch (cause) {
      setTestResult({ ok: false, message: errorMessage(cause) });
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
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{channel ? t("channels.edit") : t("channels.new")}</DialogTitle>
            <DialogDescription>{t("channels.subtitle")}</DialogDescription>
          </DialogHeader>
          <form className="grid min-h-0 grid-rows-[minmax(0,1fr)_auto]" onSubmit={submit}>
            <div className="flex flex-col gap-3 px-4 py-3">
              {error ? <ErrorBlock error={errorMessage(error)} /> : null}

              <div className="grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="channel-name" required>
                    {t("channels.name")}
                  </FieldLabel>
                  <Input
                    id="channel-name"
                    placeholder={t("channels.namePlaceholder")}
                    value={name}
                    onChange={(event) => setName(event.target.value)}
                    required
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="channel-type">{t("channels.type")}</FieldLabel>
                  <Select value={type} onValueChange={(value) => setType(value as ChannelType)}>
                    <SelectTrigger id="channel-type">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="webhook">{t("channels.typeWebhook")}</SelectItem>
                      <SelectItem value="plugin">{t("channels.typePlugin")}</SelectItem>
                    </SelectContent>
                  </Select>
                </Field>
              </div>

              {type === "webhook" ? (
                <div className="flex flex-col gap-3">
                  <h4 className="text-xs font-medium">{t("channels.webhookConfig")}</h4>
                  <div className="grid gap-3 sm:grid-cols-[1fr_8rem]">
                    <Field>
                      <FieldLabel htmlFor="channel-url" required>
                        {t("channels.url")}
                      </FieldLabel>
                      <Input
                        id="channel-url"
                        type="url"
                        inputMode="url"
                        className="font-mono"
                        placeholder={t("channels.urlPlaceholder")}
                        value={url}
                        onChange={(event) => setUrl(event.target.value)}
                        required
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="channel-method">{t("channels.method")}</FieldLabel>
                      <Select value={method} onValueChange={(value) => value && setMethod(value)}>
                        <SelectTrigger id="channel-method">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {METHODS.map((option) => (
                            <SelectItem key={option} value={option}>
                              {option}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </Field>
                  </div>

                  <Field>
                    <FieldLabel>{t("channels.headers")}</FieldLabel>
                    <div className="flex flex-col gap-1.5">
                      {headers.map((row, index) => (
                        <div key={index} className="flex flex-col gap-1">
                          <div className="flex items-center gap-1.5">
                            <Input
                              placeholder={t("channels.headerName")}
                              aria-label={t("channels.headerNameLabel")}
                              aria-invalid={headerValidation.errors[index] !== undefined || undefined}
                              value={row.key}
                              onChange={(event) =>
                                setHeaders((current) =>
                                  current.map((item, position) =>
                                    position === index ? { ...item, key: event.target.value } : item,
                                  ),
                                )
                              }
                            />
                            <Input
                              placeholder={t("channels.headerValue")}
                              aria-label={t("channels.headerValueLabel")}
                              aria-invalid={headerValidation.errors[index] !== undefined || undefined}
                              value={row.value}
                              onChange={(event) =>
                                setHeaders((current) =>
                                  current.map((item, position) =>
                                    position === index ? { ...item, value: event.target.value } : item,
                                  ),
                                )
                              }
                            />
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              className={DANGER_ACTION}
                              aria-label={t("form.removeItem")}
                              onClick={() =>
                                setHeaders((current) => current.filter((_, position) => position !== index))
                              }
                            >
                              <X />
                            </Button>
                          </div>
                          {headerValidation.errors[index] ? (
                            <FieldErrorMessage>
                              {headerValidation.errors[index] === "duplicate"
                                ? t("channels.headerDuplicate")
                                : t("channels.headerIncomplete")}
                            </FieldErrorMessage>
                          ) : null}
                        </div>
                      ))}
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="self-start"
                        onClick={() => setHeaders((current) => [...current, { key: "", value: "" }])}
                      >
                        <Plus />
                        {t("action.add")}
                      </Button>
                    </div>
                  </Field>

                  <Field>
                    <FieldLabel htmlFor="channel-body">{t("channels.bodyTemplate")}</FieldLabel>
                    <Textarea
                      id="channel-body"
                      className="font-mono"
                      placeholder={t("channels.bodyPlaceholder")}
                      value={bodyTemplate}
                      onChange={(event) => setBodyTemplate(event.target.value)}
                    />

                    <FieldDescription>{t("channels.bodyTemplateHint")}</FieldDescription>
                  </Field>
                </div>
              ) : (
                <div className="flex flex-col gap-3">
                  <Field>
                    <FieldLabel htmlFor="channel-plugin" required>
                      {t("channels.plugin")}
                    </FieldLabel>
                    <Select value={pluginId} onValueChange={(value) => value && setPluginId(value)}>
                      <SelectTrigger id="channel-plugin" aria-invalid={pluginRequiredError || undefined}>
                        {pluginId === NO_PLUGIN ? (
                          <span className="text-muted-foreground">{t("channels.selectPlugin")}</span>
                        ) : (
                          pluginId
                        )}
                      </SelectTrigger>
                      <SelectContent>
                        {notifiers.map((plugin) => (
                          <SelectItem key={plugin.id} value={plugin.id}>
                            {plugin.id}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>

                    {pluginRequiredError ? <FieldErrorMessage>{t("channels.pluginRequired")}</FieldErrorMessage> : null}
                    {!plugins.isPending && notifiers.length === 0 ? (
                      <FieldDescription>
                        {t("channels.noNotifierPlugins")}{" "}
                        <RouteLink route={{ name: "plugins" }} className="underline underline-offset-2">
                          {t("monitors.goPlugins")}
                        </RouteLink>
                      </FieldDescription>
                    ) : null}
                  </Field>
                  {pluginId !== NO_PLUGIN ? (
                    <>
                      <h4 className="text-xs font-medium">{t("channels.pluginConfig")}</h4>
                      {pluginDetail.isPending ? (
                        <LoadingBlock rows={2} />
                      ) : pluginDetail.error ? (
                        <ErrorBlock error={pluginDetail.error} onRetry={() => void pluginDetail.refetch()} />
                      ) : (
                        <SchemaForm
                          fields={fields}
                          values={pluginValues}
                          errors={pluginErrors}
                          idPrefix="channel-config"
                          onChange={(path, value) => setPluginValues((current) => ({ ...current, [path]: value }))}
                        />
                      )}
                    </>
                  ) : null}
                </div>
              )}

              <Field orientation="horizontal">
                <FieldContent>
                  <FieldLabel htmlFor="channel-enabled">{t("monitors.enabled")}</FieldLabel>
                  {channel ? <FieldDescription>{t("channels.testSavedHint")}</FieldDescription> : null}
                </FieldContent>
                <Switch
                  id="channel-enabled"
                  aria-label={t("monitors.enabled")}
                  checked={enabled}
                  onCheckedChange={setEnabled}
                />
              </Field>

              {testResult ? (
                <p
                  className={cn(
                    "rounded-md border px-3 py-2 text-xs",
                    testResult.ok ? "border-up/30 bg-up-soft text-up" : "border-down/30 bg-down-soft text-down",
                  )}
                >
                  {testResult.ok ? t("channels.testOk") : t("channels.testFailed")} — {testResult.message}
                </p>
              ) : null}
            </div>
            <DialogFooter>
              {channel ? (
                <Button
                  type="button"
                  variant="ghost"
                  className="mr-auto"
                  disabled={submitting}
                  onClick={() => void sendTest()}
                >
                  <Send />
                  {t("action.test")}
                </Button>
              ) : null}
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
