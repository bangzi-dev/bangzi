import { Copy, KeyRound, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Field } from "@/components/field";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader } from "@/components/states";
import { useToast } from "@/components/toast";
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
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { formatRelativeTime } from "@/lib/format";
import type { Probe, Settings } from "@/lib/types";
import { useAsync } from "@/lib/use-async";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";

const DEFAULT_THEME = "default";

function timeZones(): string[] {
  const supported = (Intl as { supportedValuesOf?: (key: string) => string[] }).supportedValuesOf;
  const local = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const zones = supported ? supported("timeZone") : [local];
  return zones.includes(local) ? zones : [local, ...zones];
}

export function SettingsPage() {
  const { t, locale } = useI18n();
  const { toast } = useToast();
  const settings = useAsync(() => api.settings(), []);
  const plugins = useAsync(() => api.plugins(), []);
  const probes = useAsync(() => api.probes(), []);

  const [form, setForm] = useState<Settings | null>(null);
  const [saving, setSaving] = useState(false);
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [passwordError, setPasswordError] = useState<string | null>(null);
  const [probeName, setProbeName] = useState("");
  const [probeLocation, setProbeLocation] = useState("");
  const [token, setToken] = useState<string | null>(null);
  const [deletingProbe, setDeletingProbe] = useState<Probe | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (settings.data) setForm(settings.data);
  }, [settings.data]);

  const zones = useMemo(timeZones, []);
  const themes = (plugins.data ?? []).filter((plugin) => plugin.kind === "theme");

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
      toast({ title: t("state.saved") });
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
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
      toast({ title: t("settings.passwordChanged") });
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
      toast({ title: t("settings.probeCreated") });
      probes.reload();
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
    } finally {
      setBusy(false);
    }
  };

  const removeProbe = async (probe: Probe) => {
    setBusy(true);
    try {
      await api.deleteProbe(probe.id);
      toast({ title: t("settings.probeDeleted") });
      setDeletingProbe(null);
      probes.reload();
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
    } finally {
      setBusy(false);
    }
  };

  const copyToken = async () => {
    if (!token) return;
    try {
      await navigator.clipboard.writeText(token);
      toast({ title: t("action.copied") });
    } catch (cause) {
      toast({ title: errorMessage(cause), variant: "error" });
    }
  };

  return (
    <>
      <PageHeader
        title={t("settings.title")}
        description={t("settings.subtitle")}
        actions={
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              settings.reload();
              plugins.reload();
              probes.reload();
            }}
          >
            <RefreshCw />
            {t("action.refresh")}
          </Button>
        }
      />

      {settings.error ? <ErrorBlock error={settings.error} onRetry={settings.reload} /> : null}
      {settings.loading && !form ? <LoadingBlock rows={5} /> : null}

      {form ? (
        <form className="grid gap-4 lg:grid-cols-2" onSubmit={save}>
          <Card>
            <CardHeader>
              <CardTitle>{t("settings.general")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <Field label={t("settings.registry")} htmlFor="registry" description={t("settings.registryHint")}>
                <Input
                  id="registry"
                  className="font-mono"
                  value={form.pluginRegistry}
                  onChange={(event) => update("pluginRegistry", event.target.value)}
                />
              </Field>
              <Field label={t("settings.indexUrl")} htmlFor="index-url" description={t("settings.indexUrlHint")}>
                <Input
                  id="index-url"
                  className="font-mono"
                  value={form.indexUrl}
                  onChange={(event) => update("indexUrl", event.target.value)}
                />
              </Field>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t("settings.retentionDays")} htmlFor="retention" description={t("settings.retentionHint")}>
                  <Input
                    id="retention"
                    type="number"
                    min={1}
                    value={form.retentionDays}
                    onChange={(event) => update("retentionDays", Number(event.target.value))}
                  />
                </Field>
                <Field label={t("settings.timezone")} htmlFor="timezone">
                  <Select value={form.timezone} onValueChange={(value) => update("timezone", value)}>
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
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>{t("settings.statusPage")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <div className="flex items-center justify-between gap-3">
                <span className="text-xs font-medium">{t("settings.statusPageEnabled")}</span>
                <Switch checked={form.statusPageEnabled} onCheckedChange={(checked) => update("statusPageEnabled", checked)} />
              </div>
              <div className="flex items-center justify-between gap-3">
                <span className="text-xs font-medium">{t("settings.allowIndexing")}</span>
                <Switch checked={form.allowIndexing} onCheckedChange={(checked) => update("allowIndexing", checked)} />
              </div>
              <Field
                label={t("settings.statusPagePassword")}
                htmlFor="status-password"
                description={t("settings.statusPagePasswordHint")}
              >
                <Input
                  id="status-password"
                  type="password"
                  autoComplete="new-password"
                  value={form.statusPagePassword}
                  onChange={(event) => update("statusPagePassword", event.target.value)}
                />
              </Field>
              <Field label={t("settings.activeTheme")} htmlFor="theme">
                <Select value={form.activeTheme || DEFAULT_THEME} onValueChange={(value) => update("activeTheme", value)}>
                  <SelectTrigger id="theme">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={DEFAULT_THEME}>{t("settings.defaultTheme")}</SelectItem>
                    {themes.map((plugin) => (
                      <SelectItem key={plugin.id} value={plugin.id}>
                        {plugin.id}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </CardContent>
          </Card>

          <div className="lg:col-span-2">
            <Button type="submit" disabled={saving}>
              {t("action.save")}
            </Button>
          </div>
        </form>
      ) : null}

      <Card>
        <CardHeader>
          <CardTitle>{t("settings.password")}</CardTitle>
        </CardHeader>
        <CardContent>
          <form className="grid gap-3 sm:grid-cols-3" onSubmit={changePassword}>
            {passwordError ? <ErrorBlock className="sm:col-span-3" error={passwordError} /> : null}
            <Field label={t("settings.currentPassword")} htmlFor="current-password">
              <Input
                id="current-password"
                type="password"
                autoComplete="current-password"
                value={currentPassword}
                onChange={(event) => setCurrentPassword(event.target.value)}
                required
              />
            </Field>
            <Field label={t("settings.newPassword")} htmlFor="new-password">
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
            <Field label={t("settings.confirmPassword")} htmlFor="confirm-password">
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
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t("settings.probes")}</CardTitle>
          <CardDescription>{t("settings.probesHint")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          {probes.error ? <ErrorBlock error={probes.error} onRetry={probes.reload} /> : null}

          {token ? (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-degraded/40 bg-degraded-soft px-3 py-2">
              <div className="min-w-0">
                <p className="text-xs font-medium text-degraded">{t("settings.probeToken")}</p>
                <p className="truncate font-mono text-xs">{token}</p>
                <p className="text-xs text-muted-foreground">{t("settings.probeTokenHint")}</p>
              </div>
              <Button variant="outline" size="sm" onClick={() => void copyToken()}>
                <Copy />
                {t("action.copy")}
              </Button>
            </div>
          ) : null}

          <form className="flex flex-wrap items-end gap-2" onSubmit={createProbe}>
            <Field label={t("settings.probeName")} htmlFor="probe-name" className="min-w-48 flex-1">
              <Input id="probe-name" value={probeName} onChange={(event) => setProbeName(event.target.value)} required />
            </Field>
            <Field label={t("settings.probeLocation")} htmlFor="probe-location" className="min-w-48 flex-1">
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

          <Separator />

          {(probes.data ?? []).length === 0 ? (
            <EmptyBlock className="border-0" message={t("settings.noProbes")} />
          ) : (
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
                        size="icon"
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
        </CardContent>
      </Card>

      <AlertDialog open={deletingProbe !== null} onOpenChange={(open) => !open && setDeletingProbe(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("action.remove")}</AlertDialogTitle>
            <AlertDialogDescription>{t("settings.probeDeleteConfirm", { name: deletingProbe?.name ?? "" })}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={busy} onClick={() => deletingProbe && void removeProbe(deletingProbe)}>
              {t("action.remove")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
