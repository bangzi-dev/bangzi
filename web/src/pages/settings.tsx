import {
  Bug,
  Check,
  Copy,
  Database,
  ExternalLink,
  GitFork,
  Info,
  KeyRound,
  Plug,
  Plus,
  Radio,
  SlidersHorizontal,
  Tag,
  Ticket,
  Trash2,
  X,
  type LucideIcon,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  Field,
  FieldContent,
  FieldError as FieldErrorMessage,
  FieldLabel,
  FieldDescription,
} from "@/components/ui/field";
import { DiscardChangesDialog } from "@/components/dirty-close-dialog";
import { ISSUES_URL, RELEASES_URL, REPO_URL } from "@/components/project-links";
import { listTimeZones } from "@/lib/timezones";
import { isHttpUrl, parseBoundedInteger } from "@/lib/form-validation";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { Panel } from "@/components/panel";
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
import { CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { BUILD_REFRESH_EVENT } from "@/lib/build-info";
import { formatDateTime, formatRelativeTime } from "@/lib/format";
import type { APIToken, Probe, Settings } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import {
  cacheSettings,
  invalidateProbeQueries,
  invalidateTokenQueries,
  useProbesQuery,
  useSettingsQuery,
  useTokensQuery,
} from "@/lib/queries/settings";
import { useStatusPagesQuery } from "@/lib/queries/status-pages";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";
import { toast } from "sonner";
import { DANGER_ACTION } from "@/lib/styles";

// Radix Select reserves the empty string, so "no choice" needs its own value.
const ENTRY_PAGE_FIRST = "__first__";

function PanelTitle({ icon: Icon, children }: { icon: LucideIcon; children: React.ReactNode }) {
  return (
    <CardTitle className="flex items-center gap-2">
      <Icon className="size-4 text-muted-foreground" />
      {children}
    </CardTitle>
  );
}

export function SettingsPage() {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const settings = useSettingsQuery();
  const pages = useStatusPagesQuery();
  const probes = useProbesQuery();
  const tokens = useTokensQuery();

  const [form, setForm] = useState<Settings | null>(null);
  const [saving, setSaving] = useState(false);
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [passwordError, setPasswordError] = useState<string | null>(null);
  const [probeName, setProbeName] = useState("");
  const [probeLocation, setProbeLocation] = useState("");
  const [token, setToken] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [deletingProbe, setDeletingProbe] = useState<Probe | null>(null);
  const [newTokenName, setNewTokenName] = useState("");
  const [apiToken, setAPIToken] = useState<string | null>(null);
  const [apiTokenCopied, setAPITokenCopied] = useState(false);
  const [deletingToken, setDeletingToken] = useState<APIToken | null>(null);
  const [passwordBusy, setPasswordBusy] = useState(false);
  const [probeBusy, setProbeBusy] = useState(false);
  const [tokenBusy, setTokenBusy] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<Record<string, boolean>>({});
  const [refreshConfirmOpen, setRefreshConfirmOpen] = useState(false);

  // Initialize the form once from the first payload (cached or fresh).
  // Later background refetches must not overwrite in-progress edits; the
  // header refresh button is the explicit reset path (see refreshSettings).
  const formInitialized = useRef(false);
  useEffect(() => {
    if (settings.data && !formInitialized.current) {
      formInitialized.current = true;
      setForm(settings.data);
    }
  }, [settings.data]);

  // A stored zone the browser does not list would leave the select blank.
  const zones = useMemo(() => listTimeZones(form?.timezone), [form?.timezone]);
  const update = <K extends keyof Settings>(key: K, value: Settings[K]) => {
    setForm((current) => (current ? { ...current, [key]: value } : current));
  };

  const dirty = form !== null && settings.data !== undefined && JSON.stringify(form) !== JSON.stringify(settings.data);

  const save = async (event: FormEvent) => {
    event.preventDefault();
    if (!form) return;
    const errors: Record<string, boolean> = {};
    if (!isHttpUrl(form.pluginRegistry)) errors.registry = true;
    if (!isHttpUrl(form.indexUrl)) errors.indexUrl = true;
    if (parseBoundedInteger(String(form.retentionDays), 1) === null) errors.retention = true;
    if (parseBoundedInteger(String(form.incidentRetentionDays), 0) === null) errors.incidentRetention = true;
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0) return;
    setSaving(true);
    try {
      const saved = await api.updateSettings({
        ...form,
        pluginRegistry: form.pluginRegistry.trim(),
        indexUrl: form.indexUrl.trim(),
      });
      setForm(saved);
      cacheSettings(queryClient, saved);
      // Turning the update check on should show the notice now, not after a
      // reload: the badge refetches the version when this fires.
      window.dispatchEvent(new Event(BUILD_REFRESH_EVENT));
      toast(t("state.saved"));
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setSaving(false);
    }
  };

  const changePassword = async (event: FormEvent) => {
    event.preventDefault();
    if (newPassword !== confirmPassword) {
      setPasswordError(t("settings.passwordMismatch"));
      return;
    }
    setPasswordError(null);
    setPasswordBusy(true);
    try {
      await api.changePassword(currentPassword, newPassword);
      toast(t("settings.passwordChanged"));
      setCurrentPassword("");
      setNewPassword("");
      setConfirmPassword("");
    } catch (cause) {
      setPasswordError(errorMessage(cause));
    } finally {
      setPasswordBusy(false);
    }
  };

  const createProbe = async (event: FormEvent) => {
    event.preventDefault();
    setProbeBusy(true);
    try {
      const created = await api.createProbe(probeName, probeLocation);
      setToken(created.token);
      setProbeName("");
      setProbeLocation("");
      toast(t("settings.probeCreated"));
      void invalidateProbeQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setProbeBusy(false);
    }
  };

  const removeProbe = async (probe: Probe) => {
    setProbeBusy(true);
    try {
      await api.deleteProbe(probe.id);
      toast(t("settings.probeDeleted"));
      setDeletingProbe(null);
      void invalidateProbeQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setProbeBusy(false);
    }
  };

  const createAPIToken = async (event: FormEvent) => {
    event.preventDefault();
    setTokenBusy(true);
    try {
      const created = await api.createToken(newTokenName);
      setAPIToken(created.token);
      setNewTokenName("");
      toast(t("settings.tokenCreatedToast"));
      void invalidateTokenQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setTokenBusy(false);
    }
  };

  const removeToken = async (token: APIToken) => {
    setTokenBusy(true);
    try {
      await api.deleteToken(token.id);
      toast(t("settings.tokenRevoked"));
      setDeletingToken(null);
      void invalidateTokenQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setTokenBusy(false);
    }
  };

  // The header refresh is an explicit reset: refetch everything and adopt
  // the fresh settings into the form (the background sync effect above
  // deliberately does not overwrite edits on its own). With unsaved edits
  // on screen it asks first, since adopting the fresh copy discards them.
  const refreshSettings = async () => {
    const [fresh] = await Promise.all([settings.refetch(), pages.refetch(), probes.refetch(), tokens.refetch()]);
    if (fresh.data) setForm(fresh.data);
  };
  const requestRefresh = () => {
    if (dirty) setRefreshConfirmOpen(true);
    else void refreshSettings();
  };

  const copyAPIToken = async () => {
    if (!apiToken) return;
    try {
      await navigator.clipboard.writeText(apiToken);
      toast(t("action.copied"));
      setAPITokenCopied(true);
      window.setTimeout(() => setAPITokenCopied(false), 1600);
    } catch (cause) {
      toast.error(errorMessage(cause));
    }
  };

  const copyToken = async () => {
    if (!token) return;
    try {
      await navigator.clipboard.writeText(token);
      toast(t("action.copied"));
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch (cause) {
      toast.error(errorMessage(cause));
    }
  };

  const sections: Array<{ id: string; label: string; icon: LucideIcon }> = [
    { id: "general", label: t("settings.section.general"), icon: SlidersHorizontal },
    { id: "plugins", label: t("settings.section.plugins"), icon: Plug },
    { id: "data", label: t("settings.section.data"), icon: Database },
    { id: "security", label: t("settings.section.security"), icon: KeyRound },
    { id: "probes", label: t("settings.section.probes"), icon: Radio },
    { id: "api", label: t("settings.section.api"), icon: Ticket },
    { id: "about", label: t("settings.section.about"), icon: Info },
  ];
  const passwordMismatch = confirmPassword !== "" && newPassword !== confirmPassword;

  const scrollToSection = (id: string) => {
    document.getElementById(`settings-${id}`)?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  return (
    <>
      <PageHeader
        title={t("settings.title")}
        description={t("settings.subtitle")}
        actions={
          <RefreshButton
            onRefresh={requestRefresh}
            busy={settings.isFetching || pages.isFetching || probes.isFetching || tokens.isFetching}
          />
        }
      />
      <DiscardChangesDialog
        open={refreshConfirmOpen}
        onConfirm={() => {
          setRefreshConfirmOpen(false);
          void refreshSettings();
        }}
        onCancel={() => setRefreshConfirmOpen(false)}
      />

      {settings.error ? <ErrorBlock error={settings.error} onRetry={() => void settings.refetch()} /> : null}
      {settings.isPending && !form ? <LoadingBlock rows={5} /> : null}

      {form ? (
        <div className="flex flex-col gap-6 lg:flex-row">
          <nav aria-label={t("settings.title")} className="lg:w-44 lg:shrink-0">
            <div className="flex gap-1 overflow-x-auto pb-1 lg:sticky lg:top-6 lg:flex-col lg:overflow-visible">
              {sections.map((section) => (
                <button
                  key={section.id}
                  type="button"
                  onClick={() => scrollToSection(section.id)}
                  className="flex flex-none items-center gap-2 rounded-xl px-3 py-2 text-sm whitespace-nowrap text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                >
                  <section.icon className="size-4" />
                  {section.label}
                </button>
              ))}
            </div>
          </nav>

          <div className="min-w-0 flex-1 space-y-4">
            <form onSubmit={save} className="space-y-4">
              <section id="settings-general" className="scroll-mt-6">
                <Panel>
                  <CardHeader>
                    <PanelTitle icon={SlidersHorizontal}>{t("settings.section.general")}</PanelTitle>
                  </CardHeader>
                  <CardContent className="flex flex-col gap-3">
                    <div className="grid gap-3 sm:grid-cols-2">
                      <Field>
                        <FieldLabel htmlFor="timezone">{t("settings.timezone")}</FieldLabel>
                        <Select value={form.timezone} onValueChange={(value) => value && update("timezone", value)}>
                          <SelectTrigger id="timezone">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {zones.map((zone) => (
                              <SelectItem key={zone} value={zone}>
                                {zone}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="entry-page">{t("settings.entryPage")}</FieldLabel>
                        <Select
                          value={form.entryPageSlug || ENTRY_PAGE_FIRST}
                          onValueChange={(value) =>
                            update("entryPageSlug", !value || value === ENTRY_PAGE_FIRST ? "" : value)
                          }
                        >
                          <SelectTrigger id="entry-page">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value={ENTRY_PAGE_FIRST}>{t("settings.entryPageFirst")}</SelectItem>
                            {(pages.data ?? []).map((page) => (
                              <SelectItem key={page.id} value={page.slug}>
                                {page.title}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FieldDescription>{t("settings.entryPageHint")}</FieldDescription>
                      </Field>
                    </div>
                  </CardContent>
                </Panel>
              </section>

              <section id="settings-plugins" className="scroll-mt-6">
                <Panel>
                  <CardHeader>
                    <PanelTitle icon={Plug}>{t("settings.section.plugins")}</PanelTitle>
                  </CardHeader>
                  <CardContent className="flex flex-col gap-3">
                    <Field data-invalid={fieldErrors.registry || undefined}>
                      <FieldLabel htmlFor="registry">{t("settings.registry")}</FieldLabel>
                      <Input
                        id="registry"
                        type="url"
                        inputMode="url"
                        className="font-mono"
                        placeholder={t("settings.registryPlaceholder")}
                        aria-invalid={fieldErrors.registry || undefined}
                        value={form.pluginRegistry}
                        onChange={(event) => update("pluginRegistry", event.target.value)}
                      />
                      {fieldErrors.registry ? (
                        <FieldErrorMessage>{t("settings.urlInvalid")}</FieldErrorMessage>
                      ) : (
                        <FieldDescription>{t("settings.registryHint")}</FieldDescription>
                      )}
                    </Field>
                    <Field data-invalid={fieldErrors.indexUrl || undefined}>
                      <FieldLabel htmlFor="index-url">{t("settings.indexUrl")}</FieldLabel>
                      <Input
                        id="index-url"
                        type="url"
                        inputMode="url"
                        className="font-mono"
                        placeholder={t("settings.indexUrlPlaceholder")}
                        aria-invalid={fieldErrors.indexUrl || undefined}
                        value={form.indexUrl}
                        onChange={(event) => update("indexUrl", event.target.value)}
                      />
                      {fieldErrors.indexUrl ? (
                        <FieldErrorMessage>{t("settings.urlInvalid")}</FieldErrorMessage>
                      ) : (
                        <FieldDescription>{t("settings.indexUrlHint")}</FieldDescription>
                      )}
                    </Field>
                  </CardContent>
                </Panel>
              </section>

              <section id="settings-data" className="scroll-mt-6">
                <Panel>
                  <CardHeader>
                    <PanelTitle icon={Database}>{t("settings.section.data")}</PanelTitle>
                  </CardHeader>
                  <CardContent className="flex flex-col gap-3">
                    <div className="grid gap-3 sm:grid-cols-2">
                      <Field data-invalid={fieldErrors.retention || undefined}>
                        <FieldLabel htmlFor="retention" required>
                          {t("settings.retentionDays")}
                        </FieldLabel>
                        <Input
                          id="retention"
                          type="number"
                          inputMode="numeric"
                          min={1}
                          placeholder={t("settings.retentionDaysPlaceholder")}
                          aria-invalid={fieldErrors.retention || undefined}
                          value={form.retentionDays}
                          onChange={(event) => update("retentionDays", Number(event.target.value))}
                        />
                        {fieldErrors.retention ? (
                          <FieldErrorMessage>{t("settings.retentionInvalid")}</FieldErrorMessage>
                        ) : (
                          <FieldDescription>{t("settings.retentionHint")}</FieldDescription>
                        )}
                      </Field>
                      <Field data-invalid={fieldErrors.incidentRetention || undefined}>
                        <FieldLabel htmlFor="incident-retention">{t("settings.incidentRetentionDays")}</FieldLabel>
                        <Input
                          id="incident-retention"
                          type="number"
                          inputMode="numeric"
                          min={0}
                          placeholder={t("settings.incidentRetentionDaysPlaceholder")}
                          aria-invalid={fieldErrors.incidentRetention || undefined}
                          value={form.incidentRetentionDays}
                          onChange={(event) => update("incidentRetentionDays", Number(event.target.value))}
                        />
                        {fieldErrors.incidentRetention ? (
                          <FieldErrorMessage>{t("settings.retentionInvalid")}</FieldErrorMessage>
                        ) : (
                          <FieldDescription>{t("settings.incidentRetentionHint")}</FieldDescription>
                        )}
                      </Field>
                    </div>
                    <Field orientation="horizontal">
                      <FieldContent>
                        <FieldLabel htmlFor="metrics-enabled">{t("settings.metricsEnabled")}</FieldLabel>
                        <FieldDescription>{t("settings.metricsHint")}</FieldDescription>
                      </FieldContent>
                      <Switch
                        id="metrics-enabled"
                        aria-label={t("settings.metricsEnabled")}
                        checked={form.metricsEnabled}
                        onCheckedChange={(checked) => update("metricsEnabled", checked)}
                      />
                    </Field>
                    {/* Off by default and the hint says why: this is the one outbound
                        request the server makes that the operator did not configure. */}
                    <Field orientation="horizontal">
                      <FieldContent>
                        <FieldLabel htmlFor="update-check">{t("settings.updateCheck")}</FieldLabel>
                        <FieldDescription>{t("settings.updateCheckHint")}</FieldDescription>
                      </FieldContent>
                      <Switch
                        id="update-check"
                        aria-label={t("settings.updateCheck")}
                        checked={form.updateCheckEnabled}
                        onCheckedChange={(checked) => update("updateCheckEnabled", checked)}
                      />
                    </Field>
                  </CardContent>
                </Panel>
              </section>

              <div className="sticky bottom-4 z-10 flex items-center justify-between gap-3 rounded-2xl bg-card px-4 py-3 shadow-lg ring-1 ring-border/60">
                <span className="flex items-center gap-2 text-xs text-muted-foreground">
                  {dirty ? (
                    <>
                      <span className="size-2 rounded-full bg-degraded" aria-hidden />
                      {t("settings.unsavedHint")}
                    </>
                  ) : (
                    t("settings.subtitle")
                  )}
                </span>
                <Button type="submit" disabled={saving || !dirty}>
                  {t("settings.saveGeneral")}
                </Button>
              </div>
            </form>

            <section id="settings-security" className="scroll-mt-6">
              <Panel>
                <CardHeader>
                  <PanelTitle icon={KeyRound}>{t("settings.section.security")}</PanelTitle>
                  <CardDescription>{t("settings.password")}</CardDescription>
                </CardHeader>
                <CardContent>
                  <form className="grid gap-3 sm:grid-cols-3" onSubmit={changePassword}>
                    {passwordError ? <ErrorBlock className="sm:col-span-3" error={passwordError} /> : null}
                    <Field>
                      <FieldLabel htmlFor="current-password" required>
                        {t("settings.currentPassword")}
                      </FieldLabel>
                      <Input
                        id="current-password"
                        type="password"
                        autoComplete="current-password"
                        value={currentPassword}
                        onChange={(event) => setCurrentPassword(event.target.value)}
                        required
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="new-password" required>
                        {t("settings.newPassword")}
                      </FieldLabel>
                      <Input
                        id="new-password"
                        type="password"
                        autoComplete="new-password"
                        minLength={8}
                        value={newPassword}
                        onChange={(event) => setNewPassword(event.target.value)}
                        required
                      />
                      <FieldDescription>{t("settings.passwordRuleLength")}</FieldDescription>
                    </Field>
                    <Field data-invalid={passwordMismatch || undefined}>
                      <FieldLabel htmlFor="confirm-password" required>
                        {t("settings.confirmPassword")}
                      </FieldLabel>
                      <Input
                        id="confirm-password"
                        type="password"
                        autoComplete="new-password"
                        minLength={8}
                        value={confirmPassword}
                        aria-invalid={passwordMismatch || undefined}
                        onChange={(event) => setConfirmPassword(event.target.value)}
                        required
                      />
                      {passwordMismatch ? (
                        <FieldErrorMessage>{t("settings.passwordMismatch")}</FieldErrorMessage>
                      ) : null}
                    </Field>
                    <div className="sm:col-span-3">
                      <Button type="submit" variant="outline" disabled={passwordBusy}>
                        <KeyRound />
                        {t("settings.updatePassword")}
                      </Button>
                    </div>
                  </form>
                </CardContent>
              </Panel>
            </section>

            <section id="settings-probes" className="scroll-mt-6">
              <Panel className="gap-0 py-0">
                <CardHeader className="border-b py-4">
                  <PanelTitle icon={Radio}>{t("settings.section.probes")}</PanelTitle>
                  <CardDescription>{t("settings.probesHint")}</CardDescription>
                </CardHeader>
                <CardContent className="space-y-4 py-5">
                  {probes.error ? <ErrorBlock error={probes.error} onRetry={() => void probes.refetch()} /> : null}
                  {probes.isPending ? <LoadingBlock rows={2} /> : null}

                  {token ? (
                    <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-degraded-soft px-3.5 py-2.5 ring-1 ring-degraded/25">
                      <div className="min-w-0">
                        <p className="text-xs font-medium text-degraded">{t("settings.probeToken")}</p>
                        <p className="font-mono text-xs break-all">{token}</p>
                        <p className="text-xs text-muted-foreground">{t("settings.probeTokenHint")}</p>
                      </div>
                      <div className="flex gap-2">
                        <Button variant="outline" size="sm" onClick={() => void copyToken()}>
                          {copied ? <Check /> : <Copy />}
                          {t("action.copy")}
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => setToken(null)}
                          aria-label={t("settings.tokenDismiss")}
                        >
                          <X />
                        </Button>
                      </div>
                    </div>
                  ) : null}

                  <form className="flex flex-wrap items-end gap-2" onSubmit={createProbe}>
                    <Field className="min-w-48 flex-1">
                      <FieldLabel htmlFor="probe-name" required>
                        {t("settings.probeName")}
                      </FieldLabel>
                      <Input
                        id="probe-name"
                        placeholder={t("settings.probeNamePlaceholder")}
                        value={probeName}
                        onChange={(event) => setProbeName(event.target.value)}
                        required
                      />
                    </Field>
                    <Field className="min-w-48 flex-1">
                      <FieldLabel htmlFor="probe-location" required>
                        {t("settings.probeLocation")}
                      </FieldLabel>
                      <Input
                        id="probe-location"
                        placeholder={t("settings.probeLocationPlaceholder")}
                        value={probeLocation}
                        onChange={(event) => setProbeLocation(event.target.value)}
                        required
                      />
                    </Field>
                    <Button type="submit" variant="outline" disabled={probeBusy}>
                      <Plus />
                      {t("settings.newProbe")}
                    </Button>
                  </form>
                  <p className="text-[11px] text-muted-foreground">{t("settings.appliesImmediately")}</p>

                  {!probes.isPending && (probes.data ?? []).length === 0 ? (
                    <EmptyBlock message={t("settings.noProbes")} />
                  ) : null}
                </CardContent>
                {!probes.isPending && (probes.data ?? []).length > 0 ? (
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t("settings.probeName")}</TableHead>
                        <TableHead>{t("settings.probeLocation")}</TableHead>
                        <TableHead>{t("plugins.version")}</TableHead>
                        <TableHead>{t("settings.protocol")}</TableHead>
                        <TableHead>{t("settings.lastSeen")}</TableHead>
                        <TableHead className="w-12" />
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {(probes.data ?? []).map((probe) => (
                        <TableRow key={probe.id}>
                          <TableCell className="font-medium">{probe.name}</TableCell>
                          <TableCell className="text-xs text-muted-foreground">{probe.location}</TableCell>
                          <TableCell className="num font-mono text-xs">{probe.version ?? "—"}</TableCell>
                          <TableCell className="num font-mono text-xs">{probe.protocolVersion}</TableCell>
                          <TableCell className="num text-xs text-muted-foreground">
                            {probe.lastSeenAt
                              ? formatRelativeTime(probe.lastSeenAt, Date.now(), locale)
                              : t("settings.never")}
                          </TableCell>
                          <TableCell className="text-right">
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className={DANGER_ACTION}
                              aria-label={t("action.remove")}
                              disabled={probeBusy}
                              onClick={() => setDeletingProbe(probe)}
                            >
                              <Trash2 />
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                ) : null}
              </Panel>
            </section>

            <section id="settings-api" className="scroll-mt-6">
              <Panel className="gap-0 py-0">
                <CardHeader className="border-b py-4">
                  <PanelTitle icon={Ticket}>{t("settings.section.api")}</PanelTitle>
                  <CardDescription>{t("settings.apiTokensHint")}</CardDescription>
                </CardHeader>
                <CardContent className="space-y-4 py-5">
                  {tokens.error ? <ErrorBlock error={tokens.error} onRetry={() => void tokens.refetch()} /> : null}
                  {tokens.isPending ? <LoadingBlock rows={2} /> : null}

                  {apiToken ? (
                    <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-degraded-soft px-3.5 py-2.5 ring-1 ring-degraded/25">
                      <div className="min-w-0">
                        <p className="text-xs font-medium text-degraded">{t("settings.apiToken")}</p>
                        <p className="font-mono text-xs break-all">{apiToken}</p>
                        <p className="text-xs text-muted-foreground">{t("settings.apiTokenHint")}</p>
                      </div>
                      <div className="flex gap-2">
                        <Button variant="outline" size="sm" onClick={() => void copyAPIToken()}>
                          {apiTokenCopied ? <Check /> : <Copy />}
                          {t("action.copy")}
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => setAPIToken(null)}
                          aria-label={t("settings.tokenDismiss")}
                        >
                          <X />
                        </Button>
                      </div>
                    </div>
                  ) : null}

                  <form className="flex flex-wrap items-end gap-2" onSubmit={createAPIToken}>
                    <Field className="min-w-48 flex-1">
                      <FieldLabel htmlFor="token-name" required>
                        {t("settings.tokenName")}
                      </FieldLabel>
                      <Input
                        id="token-name"
                        value={newTokenName}
                        placeholder={t("settings.tokenNamePlaceholder")}
                        onChange={(event) => setNewTokenName(event.target.value)}
                        required
                      />
                    </Field>
                    <Button type="submit" variant="outline" disabled={tokenBusy}>
                      <Plus />
                      {t("settings.newToken")}
                    </Button>
                  </form>
                  <p className="text-[11px] text-muted-foreground">{t("settings.appliesImmediately")}</p>

                  {!tokens.isPending && (tokens.data ?? []).length === 0 ? (
                    <EmptyBlock message={t("settings.noTokens")} />
                  ) : null}
                </CardContent>
                {!tokens.isPending && (tokens.data ?? []).length > 0 ? (
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t("settings.tokenName")}</TableHead>
                        <TableHead>{t("settings.tokenCreated")}</TableHead>
                        <TableHead>{t("settings.tokenLastUsed")}</TableHead>
                        <TableHead className="w-12" />
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {(tokens.data ?? []).map((token) => (
                        <TableRow key={token.id}>
                          <TableCell className="font-medium">{token.name}</TableCell>
                          <TableCell className="num text-xs text-muted-foreground">
                            {formatDateTime(token.createdAt, locale)}
                          </TableCell>
                          <TableCell className="num text-xs text-muted-foreground">
                            {token.lastUsedAt
                              ? formatRelativeTime(token.lastUsedAt, Date.now(), locale)
                              : t("settings.never")}
                          </TableCell>
                          <TableCell className="text-right">
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className={DANGER_ACTION}
                              aria-label={t("action.remove")}
                              disabled={tokenBusy}
                              onClick={() => setDeletingToken(token)}
                            >
                              <Trash2 />
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                ) : null}
              </Panel>
            </section>

            <section id="settings-about" className="scroll-mt-6">
              <Panel>
                <CardHeader>
                  <PanelTitle icon={Info}>{t("project.title")}</PanelTitle>
                  <CardDescription>{t("project.description")}</CardDescription>
                </CardHeader>
                <CardContent className="flex flex-col gap-1">
                  {[
                    { href: REPO_URL, icon: GitFork, label: t("project.repo") },
                    { href: ISSUES_URL, icon: Bug, label: t("project.issues") },
                    { href: RELEASES_URL, icon: Tag, label: t("project.releases") },
                  ].map((link) => (
                    <a
                      key={link.href}
                      href={link.href}
                      target="_blank"
                      rel="noreferrer"
                      className="flex items-center gap-2.5 rounded-xl px-2.5 py-2 text-sm transition-colors hover:bg-muted/60"
                    >
                      <link.icon className="size-4 shrink-0 text-muted-foreground" />
                      <span className="flex-1">{link.label}</span>
                      <span className="truncate font-mono text-xs text-muted-foreground">{link.href}</span>
                      <ExternalLink className="size-3.5 shrink-0 text-muted-foreground" />
                    </a>
                  ))}
                </CardContent>
              </Panel>
            </section>
          </div>
        </div>
      ) : null}

      <AlertDialog open={deletingProbe !== null} onOpenChange={(open) => !open && setDeletingProbe(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("action.remove")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("settings.probeDeleteConfirm", { name: deletingProbe?.name ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={probeBusy}
              onClick={() => deletingProbe && void removeProbe(deletingProbe)}
            >
              {t("action.remove")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={deletingToken !== null} onOpenChange={(open) => !open && setDeletingToken(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("action.remove")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("settings.tokenDeletePrompt")} {deletingToken?.name ?? ""}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={tokenBusy}
              onClick={() => deletingToken && void removeToken(deletingToken)}
            >
              {t("action.remove")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
