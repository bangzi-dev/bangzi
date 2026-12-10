import { Check, Copy, KeyRound, Plus, Radio, SlidersHorizontal, Ticket, Trash2, type LucideIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Field, FieldLabel, FieldDescription } from "@/components/ui/field";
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

function timeZones(): string[] {
  const supported = (Intl as { supportedValuesOf?: (key: string) => string[] }).supportedValuesOf;
  const local = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const zones = supported ? supported("timeZone") : [local];
  return zones.includes(local) ? zones : [local, ...zones];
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
  const [busy, setBusy] = useState(false);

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
  const zones = useMemo(() => {
    const list = timeZones();
    return form?.timezone && !list.includes(form.timezone) ? [form.timezone, ...list] : list;
  }, [form?.timezone]);
  const update = <K extends keyof Settings>(key: K, value: Settings[K]) => {
    setForm((current) => (current ? { ...current, [key]: value } : current));
  };

  const save = async (event: FormEvent) => {
    event.preventDefault();
    if (!form) return;
    setSaving(true);
    try {
      const saved = await api.updateSettings(form);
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
    setBusy(true);
    try {
      await api.changePassword(currentPassword, newPassword);
      toast(t("settings.passwordChanged"));
      setCurrentPassword("");
      setNewPassword("");
      setConfirmPassword("");
    } catch (cause) {
      setPasswordError(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  const createProbe = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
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
      setBusy(false);
    }
  };

  const removeProbe = async (probe: Probe) => {
    setBusy(true);
    try {
      await api.deleteProbe(probe.id);
      toast(t("settings.probeDeleted"));
      setDeletingProbe(null);
      void invalidateProbeQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  const createAPIToken = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    try {
      const created = await api.createToken(newTokenName);
      setAPIToken(created.token);
      setNewTokenName("");
      toast(t("settings.tokenCreatedToast"));
      void invalidateTokenQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  const removeToken = async (token: APIToken) => {
    setBusy(true);
    try {
      await api.deleteToken(token.id);
      toast(t("settings.tokenRevoked"));
      setDeletingToken(null);
      void invalidateTokenQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  // The header refresh is an explicit reset: refetch everything and adopt
  // the fresh settings into the form (the background sync effect above
  // deliberately does not overwrite edits on its own).
  const refreshSettings = async () => {
    const [fresh] = await Promise.all([settings.refetch(), pages.refetch(), probes.refetch()]);
    if (fresh.data) setForm(fresh.data);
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

  return (
    <>
      <PageHeader
        title={t("settings.title")}
        description={t("settings.subtitle")}
        actions={
          <RefreshButton
            onRefresh={() => void refreshSettings()}
            busy={settings.isFetching || pages.isFetching || probes.isFetching}
          />
        }
      />

      {settings.error ? <ErrorBlock error={settings.error} onRetry={() => void settings.refetch()} /> : null}
      {settings.isPending && !form ? <LoadingBlock rows={5} /> : null}

      {form ? (
        <form className="grid gap-4 lg:grid-cols-2" onSubmit={save}>
          <Panel>
            <CardHeader>
              <PanelTitle icon={SlidersHorizontal}>{t("settings.general")}</PanelTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <Field>
                <FieldLabel htmlFor="registry">{t("settings.registry")}</FieldLabel>
                <Input
                  id="registry"
                  className="font-mono"
                  value={form.pluginRegistry}
                  onChange={(event) => update("pluginRegistry", event.target.value)}
                />

                <FieldDescription>{t("settings.registryHint")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="index-url">{t("settings.indexUrl")}</FieldLabel>
                <Input
                  id="index-url"
                  className="font-mono"
                  value={form.indexUrl}
                  onChange={(event) => update("indexUrl", event.target.value)}
                />

                <FieldDescription>{t("settings.indexUrlHint")}</FieldDescription>
              </Field>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="retention">{t("settings.retentionDays")}</FieldLabel>
                  <Input
                    id="retention"
                    type="number"
                    min={1}
                    value={form.retentionDays}
                    onChange={(event) => update("retentionDays", Number(event.target.value))}
                  />

                  <FieldDescription>{t("settings.retentionHint")}</FieldDescription>
                </Field>
                <Field>
                  <FieldLabel htmlFor="incident-retention">{t("settings.incidentRetentionDays")}</FieldLabel>
                  <Input
                    id="incident-retention"
                    type="number"
                    min={0}
                    value={form.incidentRetentionDays}
                    onChange={(event) => update("incidentRetentionDays", Number(event.target.value))}
                  />

                  <FieldDescription>{t("settings.incidentRetentionHint")}</FieldDescription>
                </Field>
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
              </div>
              <Field>
                <FieldLabel htmlFor="entry-page">{t("settings.entryPage")}</FieldLabel>
                <Select
                  value={form.entryPageSlug || ENTRY_PAGE_FIRST}
                  onValueChange={(value) => update("entryPageSlug", !value || value === ENTRY_PAGE_FIRST ? "" : value)}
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
              <div className="flex items-start justify-between gap-4 rounded-xl border px-3.5 py-3">
                <div className="min-w-0">
                  <FieldLabel htmlFor="metrics-enabled">{t("settings.metricsEnabled")}</FieldLabel>
                  <FieldDescription>{t("settings.metricsHint")}</FieldDescription>
                </div>
                <Switch
                  id="metrics-enabled"
                  checked={form.metricsEnabled}
                  onCheckedChange={(checked) => update("metricsEnabled", checked)}
                />
              </div>
              {/* Off by default and the hint says why: this is the one outbound
                  request the server makes that the operator did not configure. */}
              <div className="flex items-start justify-between gap-4 rounded-xl border px-3.5 py-3">
                <div className="min-w-0">
                  <FieldLabel htmlFor="update-check">{t("settings.updateCheck")}</FieldLabel>
                  <FieldDescription>{t("settings.updateCheckHint")}</FieldDescription>
                </div>
                <Switch
                  id="update-check"
                  checked={form.updateCheckEnabled}
                  onCheckedChange={(checked) => update("updateCheckEnabled", checked)}
                />
              </div>
            </CardContent>
          </Panel>

          <div className="lg:col-span-2">
            <Button type="submit" disabled={saving}>
              {t("action.save")}
            </Button>
          </div>
        </form>
      ) : null}

      <Panel>
        <CardHeader>
          <PanelTitle icon={KeyRound}>{t("settings.password")}</PanelTitle>
        </CardHeader>
        <CardContent>
          <form className="grid gap-3 sm:grid-cols-3" onSubmit={changePassword}>
            {passwordError ? <ErrorBlock className="sm:col-span-3" error={passwordError} /> : null}
            <Field>
              <FieldLabel htmlFor="current-password">{t("settings.currentPassword")}</FieldLabel>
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
              <FieldLabel htmlFor="new-password">{t("settings.newPassword")}</FieldLabel>
              <Input
                id="new-password"
                type="password"
                autoComplete="new-password"
                minLength={8}
                value={newPassword}
                onChange={(event) => setNewPassword(event.target.value)}
                required
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="confirm-password">{t("settings.confirmPassword")}</FieldLabel>
              <Input
                id="confirm-password"
                type="password"
                autoComplete="new-password"
                minLength={8}
                value={confirmPassword}
                onChange={(event) => setConfirmPassword(event.target.value)}
                required
              />
            </Field>
            <div className="sm:col-span-3">
              <Button type="submit" variant="outline" disabled={busy}>
                <KeyRound />
                {t("action.save")}
              </Button>
            </div>
          </form>
        </CardContent>
      </Panel>

      <Panel className="gap-0 py-0">
        <CardHeader className="border-b py-4">
          <PanelTitle icon={Radio}>{t("settings.probes")}</PanelTitle>
          <CardDescription>{t("settings.probesHint")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4 py-5">
          {probes.error ? <ErrorBlock error={probes.error} onRetry={() => void probes.refetch()} /> : null}

          {token ? (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-degraded-soft px-3.5 py-2.5 ring-1 ring-degraded/25">
              <div className="min-w-0">
                <p className="text-xs font-medium text-degraded">{t("settings.probeToken")}</p>
                <p className="truncate font-mono text-xs">{token}</p>
                <p className="text-xs text-muted-foreground">{t("settings.probeTokenHint")}</p>
              </div>
              <Button variant="outline" size="sm" onClick={() => void copyToken()}>
                {copied ? <Check /> : <Copy />}
                {t("action.copy")}
              </Button>
            </div>
          ) : null}

          <form className="flex flex-wrap items-end gap-2" onSubmit={createProbe}>
            <Field className="min-w-48 flex-1">
              <FieldLabel htmlFor="probe-name">{t("settings.probeName")}</FieldLabel>
              <Input
                id="probe-name"
                value={probeName}
                onChange={(event) => setProbeName(event.target.value)}
                required
              />
            </Field>
            <Field className="min-w-48 flex-1">
              <FieldLabel htmlFor="probe-location">{t("settings.probeLocation")}</FieldLabel>
              <Input
                id="probe-location"
                value={probeLocation}
                onChange={(event) => setProbeLocation(event.target.value)}
                required
              />
            </Field>
            <Button type="submit" variant="outline" disabled={busy}>
              <Plus />
              {t("settings.newProbe")}
            </Button>
          </form>

          {(probes.data ?? []).length === 0 ? <EmptyBlock message={t("settings.noProbes")} /> : null}
        </CardContent>

        {(probes.data ?? []).length === 0 ? null : (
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
                    {probe.lastSeenAt ? formatRelativeTime(probe.lastSeenAt, Date.now(), locale) : t("settings.never")}
                  </TableCell>
                  <TableCell className="text-right">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className={DANGER_ACTION}
                      aria-label={t("action.remove")}
                      onClick={() => setDeletingProbe(probe)}
                    >
                      <Trash2 />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Panel>

      <Panel className="gap-0 py-0">
        <CardHeader className="border-b py-4">
          <PanelTitle icon={Ticket}>{t("settings.apiTokens")}</PanelTitle>
          <CardDescription>{t("settings.apiTokensHint")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4 py-5">
          {tokens.error ? <ErrorBlock error={tokens.error} onRetry={() => void tokens.refetch()} /> : null}

          {apiToken ? (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-degraded-soft px-3.5 py-2.5 ring-1 ring-degraded/25">
              <div className="min-w-0">
                <p className="text-xs font-medium text-degraded">{t("settings.apiToken")}</p>
                <p className="truncate font-mono text-xs">{apiToken}</p>
                <p className="text-xs text-muted-foreground">{t("settings.apiTokenHint")}</p>
              </div>
              <Button variant="outline" size="sm" onClick={() => void copyAPIToken()}>
                {apiTokenCopied ? <Check /> : <Copy />}
                {t("action.copy")}
              </Button>
            </div>
          ) : null}

          <form className="flex flex-wrap items-end gap-2" onSubmit={createAPIToken}>
            <Field className="min-w-48 flex-1">
              <FieldLabel htmlFor="token-name">{t("settings.tokenName")}</FieldLabel>
              <Input
                id="token-name"
                value={newTokenName}
                placeholder={t("settings.tokenNamePlaceholder")}
                onChange={(event) => setNewTokenName(event.target.value)}
                required
              />
            </Field>
            <Button type="submit" variant="outline" disabled={busy}>
              <Plus />
              {t("settings.newToken")}
            </Button>
          </form>

          {(tokens.data ?? []).length === 0 ? <EmptyBlock message={t("settings.noTokens")} /> : null}
        </CardContent>

        {(tokens.data ?? []).length === 0 ? null : (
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
                    {token.lastUsedAt ? formatRelativeTime(token.lastUsedAt, Date.now(), locale) : t("settings.never")}
                  </TableCell>
                  <TableCell className="text-right">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className={DANGER_ACTION}
                      aria-label={t("action.remove")}
                      onClick={() => setDeletingToken(token)}
                    >
                      <Trash2 />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Panel>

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
              disabled={busy}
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
              disabled={busy}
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
