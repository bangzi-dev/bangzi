import {
  DndContext,
  KeyboardSensor,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  SortableContext,
  arrayMove,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { ArrowDown, ArrowUp, ExternalLink, GripVertical, Palette, Plus, Save, Trash2, Upload } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ChangeEvent, type ReactNode } from "react";
import { AnnouncementsPanel } from "@/components/announcements-panel";
import { ProviderIcon, providerLabel } from "@/components/provider-icon";
import { PluginOptionLabel } from "@/components/plugin-picker";
import { Panel } from "@/components/panel";
import { ErrorBlock, LoadingBlock, PageHeader } from "@/components/states";
import { Button } from "@/components/ui/button";
import { DurationField } from "@/components/duration-field";
import { CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError as FieldErrorMessage,
  FieldLabel,
} from "@/components/ui/field";
import { Chip } from "@/components/chip";
import { DiscardChangesDialog } from "@/components/dirty-close-dialog";
import { isBareHostname, isSlug, normalizeDomain, parseBoundedInteger } from "@/lib/form-validation";
import { navigate } from "@/lib/router";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { RouteLink } from "@/components/route-link";
import {
  NONE,
  fromDraftGroups,
  nextKey,
  scopeProbes,
  toDraftGroups,
  toStatusPageInput,
  type DraftGroup,
  type DraftMonitor,
} from "@/lib/status-page";
import { DANGER_ACTION } from "@/lib/styles";
import type { Monitor, StatusPageAnalyticsType, StatusPageInput } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { useMonitorsQuery } from "@/lib/queries/monitors";
import { usePluginsQuery } from "@/lib/queries/plugins";
import { useProbesQuery } from "@/lib/queries/settings";
import { cacheStatusPage, useStatusPageQuery } from "@/lib/queries/status-pages";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

const ANALYTICS: StatusPageAnalyticsType[] = ["google", "umami", "plausible", "matomo", "rybbit"];
const LOGO_TYPES = "image/png,image/jpeg,image/gif,image/webp,image/svg+xml";

export function StatusPageEditorPage({ id }: { id: number }) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const page = useStatusPageQuery(id);
  const monitors = useMonitorsQuery();
  const probes = useProbesQuery();
  const plugins = usePluginsQuery();

  const [form, setForm] = useState<StatusPageInput | null>(null);
  const [groups, setGroups] = useState<DraftGroup[]>([]);
  const [hasLogo, setHasLogo] = useState(false);
  const [hasPassword, setHasPassword] = useState(false);
  const [logoVersion, setLogoVersion] = useState<string | undefined>(undefined);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [tab, setTab] = useState("general");
  const [passwordMode, setPasswordMode] = useState<"keep" | "set" | "clear">("keep");
  const [passwordConfirm, setPasswordConfirm] = useState("");
  const [saveErrors, setSaveErrors] = useState<Record<string, boolean>>({});
  const [leaveConfirmOpen, setLeaveConfirmOpen] = useState(false);
  const [domainInput, setDomainInput] = useState("");
  const [domainError, setDomainError] = useState<"invalid" | "duplicate" | null>(null);

  // Background refetches must not clobber an in-progress edit: the form
  // resyncs from server data only while the draft is clean. Save/upload
  // handlers set the form explicitly and clear dirty, after which the
  // next refetch resyncing is both safe and desired (fresh logo state).
  const dirtyRef = useRef(false);
  useEffect(() => {
    dirtyRef.current = dirty;
  }, [dirty]);

  useEffect(() => {
    if (!page.data || dirtyRef.current) return;
    setForm(toStatusPageInput(page.data));
    setGroups(toDraftGroups(page.data));
    setHasLogo(page.data.hasLogo);
    setHasPassword(page.data.hasPassword);
    setPasswordMode(page.data.hasPassword ? "keep" : "set");
    setLogoVersion(page.data.updatedAt);
    setDirty(false);
  }, [page.data]);

  useEffect(() => {
    if (!dirty) return;
    const handler = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", handler);
    return () => window.removeEventListener("beforeunload", handler);
  }, [dirty]);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );

  const update = <K extends keyof StatusPageInput>(key: K, value: StatusPageInput[K]) => {
    setForm((current) => (current ? { ...current, [key]: value } : current));
    setDirty(true);
  };

  const changeGroups = (next: DraftGroup[]) => {
    setGroups(next);
    setDirty(true);
  };

  const save = async () => {
    if (!form) return;
    const errors: Record<string, boolean> = {};
    if (form.title.trim() === "") errors.title = true;
    if (!isSlug(form.slug.trim())) errors.slug = true;
    if (parseBoundedInteger(String(form.autoRefreshSec), 0) === null) errors.refresh = true;
    if (form.barMode === "daily" && parseBoundedInteger(String(form.barDays), 1, 365) === null) errors.barDays = true;
    if (passwordMode === "set" && hasPassword === false && form.password !== "" && form.password !== passwordConfirm)
      errors.passwordConfirm = true;
    if (passwordMode === "set" && form.password !== "" && passwordConfirm !== "" && form.password !== passwordConfirm)
      errors.passwordConfirm = true;
    setSaveErrors(errors);
    if (Object.keys(errors).length > 0) return;
    setSaving(true);
    try {
      const payload: StatusPageInput = {
        ...form,
        groups: fromDraftGroups(groups),
        password: passwordMode === "set" ? form.password : "",
        clearPassword: passwordMode === "clear",
      };
      const saved = await api.updateStatusPage(id, payload);
      cacheStatusPage(queryClient, saved);
      setForm(toStatusPageInput(saved));
      setGroups(toDraftGroups(saved));
      setHasLogo(saved.hasLogo);
      setHasPassword(saved.hasPassword);
      setLogoVersion(saved.updatedAt);
      setPasswordMode(saved.hasPassword ? "keep" : "set");
      setPasswordConfirm("");
      setSaveErrors({});
      setDirty(false);
      toast(t("state.saved"));
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setSaving(false);
    }
  };

  const uploadLogo = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (!file) return;
    try {
      const saved = await api.uploadStatusPageLogo(id, file);
      cacheStatusPage(queryClient, saved);
      setHasLogo(saved.hasLogo);
      setLogoVersion(saved.updatedAt);
      toast(t("state.saved"));
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      event.target.value = "";
    }
  };

  const removeLogo = async () => {
    try {
      await api.deleteStatusPageLogo(id);
      setHasLogo(false);
      toast(t("state.deleted"));
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    }
  };

  const onGroupDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    const from = groups.findIndex((group) => group.key === active.id);
    const to = groups.findIndex((group) => group.key === over.id);
    if (from < 0 || to < 0) return;
    changeGroups(arrayMove(groups, from, to));
  };

  if (page.error) return <ErrorBlock error={page.error} onRetry={() => void page.refetch()} />;
  if (!form) return <LoadingBlock rows={6} />;

  const themes = (plugins.data ?? []).filter((plugin) => plugin.kind === "theme");
  const selectedTheme = themes.find((plugin) => plugin.id === form.themeId);
  const selectedProbes = scopeProbes(form.probeScope);

  return (
    <>
      <PageHeader
        title={t("statusPageEditor.title")}
        description={dirty ? `${form.title} · ${t("statusPageEditor.unsavedBadge")}` : form.title}
        actions={
          <>
            <RouteLink
              route={{ name: "status-pages" }}
              className="text-sm text-muted-foreground hover:text-foreground"
              onClick={(event) => {
                if (dirty) {
                  event.preventDefault();
                  setLeaveConfirmOpen(true);
                }
              }}
            >
              {t("statusPageEditor.back")}
            </RouteLink>
            <Button onClick={() => void save()} disabled={saving || !dirty}>
              <Save />
              {t("action.save")}
              {dirty ? <span className="size-1.5 rounded-full bg-current" aria-hidden /> : null}
            </Button>
          </>
        }
      />
      <DiscardChangesDialog
        open={leaveConfirmOpen}
        onConfirm={() => navigate({ name: "status-pages" })}
        onCancel={() => setLeaveConfirmOpen(false)}
      />

      {/* Panels stay mounted (except Preview, whose iframe should load
          lazily) so switching tabs never collapses the page height and
          reflows the layout — most visible on the tall Appearance tab. */}
      <Tabs value={tab} onValueChange={setTab} className="gap-4">
        {/* touch-action pan-x: a vertical swipe starting on the tab bar must
            scroll the page, not the bar; pb-[6px] pulls the trigger underline
            inside the scrollport so overflow-x:auto does not also create a
            tiny vertical scroll range (the bar jiggling up/down on touch). */}
        <TabsList
          variant="line"
          className="w-full justify-start overflow-x-auto border-b border-border/60 pb-[6px] [touch-action:pan-x] [overscroll-behavior-x:contain] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden h-10!"
        >
          {(
            ["general", "access", "appearance", "monitors", "incidents", "domains", "analytics", "preview"] as const
          ).map((tabName) => (
            <TabsTrigger key={tabName} value={tabName} className="flex-none">
              {t(`statusPageEditor.tab.${tabName}`)}
            </TabsTrigger>
          ))}
          <Button variant="ghost" size="sm" className="ml-auto flex-none" onClick={() => setTab("preview")}>
            <ExternalLink className="size-3.5" />
            {t("statusPageEditor.tab.preview")}
          </Button>
        </TabsList>

        <TabsContent value="general" keepMounted>
          <Panel>
            <CardHeader>
              <CardTitle>{t("statusPageEditor.tab.general")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <Field>
                <FieldLabel htmlFor="page-title" required>
                  {t("statusPageEditor.pageTitle")}
                </FieldLabel>
                <Input
                  id="page-title"
                  placeholder={t("statusPageEditor.titlePlaceholder")}
                  aria-invalid={saveErrors.title || undefined}
                  value={form.title}
                  onChange={(event) => update("title", event.target.value)}
                />
                {saveErrors.title ? <FieldErrorMessage>{t("statusPageEditor.titleRequired")}</FieldErrorMessage> : null}
              </Field>
              <Field>
                <FieldLabel htmlFor="page-slug" required>
                  {t("statusPageEditor.slug")}
                </FieldLabel>
                <Input
                  id="page-slug"
                  className="font-mono"
                  placeholder="service-status"
                  aria-invalid={saveErrors.slug || (form.slug !== "" && !isSlug(form.slug)) || undefined}
                  value={form.slug}
                  onChange={(event) => update("slug", event.target.value)}
                />
                {form.slug !== "" && !isSlug(form.slug) ? (
                  <FieldErrorMessage>{t("statusPages.slugInvalid")}</FieldErrorMessage>
                ) : saveErrors.slug ? (
                  <FieldErrorMessage>{t("statusPages.slugInvalid")}</FieldErrorMessage>
                ) : (
                  <FieldDescription>{t("statusPages.slugHint", { slug: form.slug || "example" })}</FieldDescription>
                )}
              </Field>
              <Field>
                <FieldLabel htmlFor="page-description">{t("statusPageEditor.description")}</FieldLabel>
                <Textarea
                  id="page-description"
                  rows={4}
                  placeholder={t("statusPageEditor.descriptionPlaceholder")}
                  value={form.description}
                  onChange={(event) => update("description", event.target.value)}
                />
                <FieldDescription>{t("statusPageEditor.markdownHint")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="page-footer">{t("statusPageEditor.footer")}</FieldLabel>
                <Textarea
                  id="page-footer"
                  rows={2}
                  placeholder={t("statusPageEditor.footerPlaceholder")}
                  value={form.footerText}
                  onChange={(event) => update("footerText", event.target.value)}
                />
                <FieldDescription>{t("statusPageEditor.markdownHint")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="page-rss">{t("statusPageEditor.rssTitle")}</FieldLabel>
                <Input
                  id="page-rss"
                  placeholder={t("statusPageEditor.rssTitlePlaceholder")}
                  value={form.rssTitle}
                  onChange={(event) => update("rssTitle", event.target.value)}
                />
                <FieldDescription>{t("statusPageEditor.rssTitleHint")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="page-language">{t("statusPageEditor.language")}</FieldLabel>
                <Select value={form.language || "auto"} onValueChange={(value) => value && update("language", value)}>
                  <SelectTrigger id="page-language">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">{t("statusPageEditor.languageAuto")}</SelectItem>
                    <SelectItem value="en">{t("statusPageEditor.languageEn")}</SelectItem>
                    <SelectItem value="zh">{t("statusPageEditor.languageZh")}</SelectItem>
                    <SelectItem value="zh-TW">{t("statusPageEditor.languageZhTw")}</SelectItem>
                    <SelectItem value="ja">{t("statusPageEditor.languageJa")}</SelectItem>
                    <SelectItem value="pt-BR">{t("statusPageEditor.languagePtBr")}</SelectItem>
                    <SelectItem value="de">{t("statusPageEditor.languageDe")}</SelectItem>
                    <SelectItem value="fr">{t("statusPageEditor.languageFr")}</SelectItem>
                    <SelectItem value="es">{t("statusPageEditor.languageEs")}</SelectItem>
                    <SelectItem value="ko">{t("statusPageEditor.languageKo")}</SelectItem>
                    <SelectItem value="ru">{t("statusPageEditor.languageRu")}</SelectItem>
                  </SelectContent>
                </Select>
                <FieldDescription>{t("statusPageEditor.languageHint")}</FieldDescription>
              </Field>
            </CardContent>
          </Panel>
        </TabsContent>

        <TabsContent value="access" keepMounted>
          <Panel>
            <CardHeader>
              <CardTitle>{t("statusPageEditor.tab.access")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              <Field orientation="horizontal">
                <FieldContent>
                  <FieldLabel htmlFor="page-published">{t("statusPageEditor.published")}</FieldLabel>
                  <FieldDescription>{t("statusPageEditor.publishedHint")}</FieldDescription>
                </FieldContent>
                <Switch
                  id="page-published"
                  aria-label={t("statusPageEditor.published")}
                  checked={form.published}
                  onCheckedChange={(checked) => update("published", checked)}
                />
              </Field>
              <Field orientation="horizontal">
                <FieldContent>
                  <FieldLabel htmlFor="page-indexing">{t("statusPageEditor.indexing")}</FieldLabel>
                </FieldContent>
                <Switch
                  id="page-indexing"
                  aria-label={t("statusPageEditor.indexing")}
                  checked={form.searchEngineIndex}
                  onCheckedChange={(checked) => update("searchEngineIndex", checked)}
                />
              </Field>

              <fieldset className="flex flex-col gap-2">
                <legend className="text-sm font-medium">{t("statusPageEditor.password")}</legend>
                {hasPassword ? (
                  <label className="flex items-center gap-2 text-sm">
                    <input
                      type="radio"
                      name="password-mode"
                      checked={passwordMode === "keep"}
                      onChange={() => setPasswordMode("keep")}
                      className="accent-primary"
                    />
                    {t("statusPageEditor.passwordModeKeep")}
                  </label>
                ) : null}
                {hasPassword ? (
                  <label className="flex items-center gap-2 text-sm">
                    <input
                      type="radio"
                      name="password-mode"
                      checked={passwordMode === "set"}
                      onChange={() => setPasswordMode("set")}
                      className="accent-primary"
                    />
                    {t("statusPageEditor.passwordModeSet")}
                  </label>
                ) : null}
                {hasPassword ? (
                  <label className="flex items-center gap-2 text-sm">
                    <input
                      type="radio"
                      name="password-mode"
                      checked={passwordMode === "clear"}
                      onChange={() => setPasswordMode("clear")}
                      className="accent-primary"
                    />
                    {t("statusPageEditor.passwordModeClear")}
                  </label>
                ) : null}
              </fieldset>

              {passwordMode === "set" ? (
                <>
                  <Field>
                    <FieldLabel htmlFor="page-password">{t("statusPageEditor.passwordModeSet")}</FieldLabel>
                    <Input
                      id="page-password"
                      type="password"
                      autoComplete="new-password"
                      value={form.password}
                      onChange={(event) => update("password", event.target.value)}
                    />
                    <FieldDescription>
                      {t(hasPassword ? "statusPageEditor.passwordHint" : "statusPageEditor.passwordHintNone")}
                    </FieldDescription>
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="page-password-confirm">{t("statusPageEditor.passwordConfirm")}</FieldLabel>
                    <Input
                      id="page-password-confirm"
                      type="password"
                      autoComplete="new-password"
                      value={passwordConfirm}
                      aria-invalid={
                        saveErrors.passwordConfirm ||
                        (form.password !== "" && passwordConfirm !== "" && form.password !== passwordConfirm) ||
                        undefined
                      }
                      onChange={(event) => setPasswordConfirm(event.target.value)}
                    />
                    {saveErrors.passwordConfirm ||
                    (form.password !== "" && passwordConfirm !== "" && form.password !== passwordConfirm) ? (
                      <FieldErrorMessage>{t("settings.passwordMismatch")}</FieldErrorMessage>
                    ) : null}
                  </Field>
                </>
              ) : null}
              {passwordMode === "keep" && hasPassword ? (
                <p className="text-xs text-muted-foreground">{t("statusPageEditor.passwordSet")}</p>
              ) : null}
            </CardContent>
          </Panel>
        </TabsContent>

        <TabsContent value="appearance" keepMounted>
          <Panel>
            <CardHeader>
              <CardTitle>{t("statusPageEditor.tab.appearance")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              <div className="grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="page-theme">{t("statusPageEditor.theme")}</FieldLabel>
                  <Select
                    value={form.themeId || NONE}
                    onValueChange={(value) => update("themeId", !value || value === NONE ? "" : value)}
                  >
                    <SelectTrigger id="page-theme">
                      {form.themeId && selectedTheme ? (
                        <PluginOptionLabel plugin={selectedTheme} />
                      ) : form.themeId ? (
                        <span className="truncate">{form.themeId}</span>
                      ) : (
                        <span className="flex min-w-0 items-center gap-2">
                          <span className="flex size-5 shrink-0 items-center justify-center rounded-[29%] bg-muted text-muted-foreground ring-1 ring-border/60">
                            <Palette className="size-3" />
                          </span>
                          {t("statusPageEditor.builtInTheme")}
                        </span>
                      )}
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NONE}>
                        <span className="flex items-center gap-2">
                          <span className="flex size-5 shrink-0 items-center justify-center rounded-[29%] bg-muted text-muted-foreground ring-1 ring-border/60">
                            <Palette className="size-3" />
                          </span>
                          {t("statusPageEditor.builtInTheme")}
                        </span>
                      </SelectItem>
                      {themes.map((plugin) => (
                        <SelectItem key={plugin.id} value={plugin.id}>
                          <PluginOptionLabel plugin={plugin} className="flex-1" />
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <Field>
                  <FieldLabel htmlFor="page-scheme">{t("statusPageEditor.colorScheme")}</FieldLabel>
                  <Select
                    value={form.colorScheme}
                    onValueChange={(value) => update("colorScheme", value as StatusPageInput["colorScheme"])}
                  >
                    <SelectTrigger id="page-scheme">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {(["auto", "light", "dark"] as const).map((scheme) => (
                        <SelectItem key={scheme} value={scheme}>
                          {t(`statusPageEditor.scheme.${scheme}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              </div>

              <Field>
                <FieldLabel htmlFor="page-logo">{t("statusPageEditor.logo")}</FieldLabel>
                <div className="flex flex-wrap items-center gap-3">
                  {hasLogo ? (
                    <img
                      src={api.statusPageLogoURL(id, logoVersion)}
                      alt=""
                      className="size-10 rounded-lg object-contain ring-1 ring-border/60"
                    />
                  ) : null}
                  <Input
                    id="page-logo"
                    type="file"
                    accept={LOGO_TYPES}
                    className="sr-only"
                    onChange={(event) => void uploadLogo(event)}
                  />
                  <Button variant="outline" size="sm" render={<label htmlFor="page-logo" className="cursor-pointer" />}>
                    <Upload />
                    {t("statusPageEditor.logoChoose")}
                  </Button>
                  {hasLogo ? (
                    <Button variant="outline" size="sm" onClick={() => void removeLogo()}>
                      <Trash2 />
                      {t("statusPageEditor.logoRemove")}
                    </Button>
                  ) : null}
                </div>
                <FieldDescription>
                  {t("statusPageEditor.logoHint")} <Chip>{t("statusPageEditor.logoInstant")}</Chip>
                </FieldDescription>
              </Field>

              <div className="grid gap-3 sm:grid-cols-3">
                <DurationField
                  id="page-refresh"
                  label={t("statusPageEditor.refresh")}
                  required={false}
                  value={Number.isFinite(form.autoRefreshSec) ? String(form.autoRefreshSec) : ""}
                  units={["second", "minute"]}
                  presets={[
                    { seconds: 0, label: t("statusPageEditor.refreshOff") },
                    { seconds: 30 },
                    { seconds: 60 },
                    { seconds: 300 },
                  ]}
                  invalid={saveErrors.refresh ? t("monitors.invalidNumber") : undefined}
                  description={t("statusPageEditor.refreshHint")}
                  onChange={(seconds) => update("autoRefreshSec", seconds === "" ? Number.NaN : Number(seconds))}
                />
                <Field>
                  <FieldLabel htmlFor="page-bar-mode">{t("statusPageEditor.barMode")}</FieldLabel>
                  <Select
                    value={form.barMode}
                    onValueChange={(value) => update("barMode", value as StatusPageInput["barMode"])}
                  >
                    <SelectTrigger id="page-bar-mode">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="daily">{t("statusPageEditor.barMode.daily")}</SelectItem>
                      <SelectItem value="beats">{t("statusPageEditor.barMode.beats")}</SelectItem>
                    </SelectContent>
                  </Select>
                </Field>
                {form.barMode === "daily" ? (
                  <Field>
                    <FieldLabel htmlFor="page-bar-days">{t("statusPageEditor.barDays")}</FieldLabel>
                    <Input
                      id="page-bar-days"
                      type="number"
                      inputMode="numeric"
                      min={1}
                      max={365}
                      placeholder={t("statusPageEditor.barDaysPlaceholder")}
                      aria-invalid={saveErrors.barDays || undefined}
                      value={form.barDays}
                      onChange={(event) => update("barDays", Number(event.target.value))}
                    />
                    {saveErrors.barDays ? <FieldErrorMessage>{t("monitors.invalidNumber")}</FieldErrorMessage> : null}
                  </Field>
                ) : null}
              </div>

              <details className="rounded-xl border border-border/60">
                <summary className="cursor-pointer px-3.5 py-3 text-xs font-medium">
                  {t("statusPageEditor.advanced")}
                </summary>
                <div className="px-3.5 pb-3.5">
                  <Field>
                    <FieldLabel htmlFor="page-css">{t("statusPageEditor.customCss")}</FieldLabel>
                    <Textarea
                      id="page-css"
                      rows={6}
                      className="font-mono text-xs"
                      placeholder={t("statusPageEditor.cssPlaceholder")}
                      spellCheck={false}
                      value={form.customCss}
                      onChange={(event) => update("customCss", event.target.value)}
                    />
                  </Field>
                </div>
              </details>

              <div className="space-y-2">
                <h4 className="text-xs font-medium text-muted-foreground">{t("statusPageEditor.displayOptions")}</h4>
                <div className="grid gap-3 sm:grid-cols-2">
                  {(
                    [
                      ["showTags", "statusPageEditor.showTags"],
                      ["showPoweredBy", "statusPageEditor.showPoweredBy"],
                      ["showCertificateExpiry", "statusPageEditor.showCertExpiry"],
                      ["showOnlyLastHeartbeat", "statusPageEditor.showLastHeartbeat"],
                    ] as const
                  ).map(([key, label]) => (
                    <Field key={key} orientation="horizontal">
                      <FieldContent>
                        <FieldLabel htmlFor={`page-${key}`}>{t(label)}</FieldLabel>
                      </FieldContent>
                      <Switch
                        id={`page-${key}`}
                        aria-label={t(label)}
                        checked={form[key]}
                        onCheckedChange={(checked) => update(key, checked)}
                      />
                    </Field>
                  ))}
                </div>
              </div>
            </CardContent>
          </Panel>
        </TabsContent>

        <TabsContent value="monitors" keepMounted>
          <div className="flex flex-col gap-3">
            <Panel>
              <CardHeader>
                <CardTitle>{t("statusPageEditor.dataScopeTitle")}</CardTitle>
              </CardHeader>
              <CardContent>
                {probes.isPending ? <LoadingBlock rows={1} /> : null}
                {probes.error ? <ErrorBlock error={probes.error} onRetry={() => void probes.refetch()} /> : null}
                <Field>
                  <FieldLabel htmlFor="page-scope">{t("statusPageEditor.probeScope")}</FieldLabel>
                  <Select
                    value={selectedProbes.length > 0 ? "selected" : form.probeScope}
                    onValueChange={(value) =>
                      update(
                        "probeScope",
                        value === "selected" ? (selectedProbes[0] ?? "local") : (value ?? form.probeScope),
                      )
                    }
                  >
                    <SelectTrigger id="page-scope">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="local">{t("statusPageEditor.probeScope.local")}</SelectItem>
                      <SelectItem value="all">{t("statusPageEditor.probeScope.all")}</SelectItem>
                      <SelectItem value="selected">{t("statusPageEditor.probeScope.selected")}</SelectItem>
                    </SelectContent>
                  </Select>
                  {selectedProbes.length > 0 ? (
                    <div className="mt-2 flex flex-wrap gap-3">
                      {[{ id: "local", name: t("statusPageEditor.probeScope.local") }, ...(probes.data ?? [])].map(
                        (probe) => (
                          <label key={probe.id} className="flex items-center gap-2 text-xs">
                            <Checkbox
                              checked={selectedProbes.includes(probe.id)}
                              onCheckedChange={(checked) => {
                                const next = checked
                                  ? [...selectedProbes, probe.id]
                                  : selectedProbes.filter((value) => value !== probe.id);
                                update("probeScope", next.length === 0 ? "local" : next.join(","));
                              }}
                            />
                            {probe.name}
                          </label>
                        ),
                      )}
                    </div>
                  ) : null}
                </Field>
              </CardContent>
            </Panel>
            {monitors.isPending ? <LoadingBlock rows={2} /> : null}
            {monitors.error ? <ErrorBlock error={monitors.error} onRetry={() => void monitors.refetch()} /> : null}

            <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onGroupDragEnd}>
              <SortableContext items={groups.map((group) => group.key)} strategy={verticalListSortingStrategy}>
                {groups.map((group) => (
                  <SortableGroup key={group.key} id={group.key} label={t("statusPageEditor.groupName")}>
                    {(handle) => (
                      <GroupCard
                        group={group}
                        handle={handle}
                        monitors={monitors.data ?? []}
                        usedMonitorIds={groups.flatMap((entry) => entry.monitors.map((monitor) => monitor.monitorId))}
                        usedByOtherGroups={groups
                          .filter((entry) => entry.key !== group.key)
                          .flatMap((entry) =>
                            entry.monitors.map((monitor) => ({
                              monitorId: monitor.monitorId,
                              groupName: entry.name || t("statusPageEditor.groupName"),
                            })),
                          )}
                        onChange={(next) =>
                          changeGroups(groups.map((entry) => (entry.key === group.key ? next : entry)))
                        }
                        onRemove={() => changeGroups(groups.filter((entry) => entry.key !== group.key))}
                      />
                    )}
                  </SortableGroup>
                ))}
              </SortableContext>
            </DndContext>

            <Button
              variant="outline"
              className="self-start"
              onClick={() =>
                changeGroups([...groups, { key: nextKey("group"), name: "", visible: true, monitors: [] }])
              }
            >
              <Plus />
              {t("statusPageEditor.addGroup")}
            </Button>
          </div>
        </TabsContent>

        <TabsContent value="incidents" keepMounted>
          <AnnouncementsPanel pageId={id} />
        </TabsContent>

        <TabsContent value="domains" keepMounted>
          <Panel>
            <CardHeader>
              <CardTitle>{t("statusPageEditor.domains")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <form
                className="flex flex-wrap items-start gap-2"
                onSubmit={(event) => {
                  event.preventDefault();
                  const domain = normalizeDomain(domainInput);
                  if (!isBareHostname(domain)) {
                    setDomainError("invalid");
                    return;
                  }
                  if (form.domains.includes(domain)) {
                    setDomainError("duplicate");
                    return;
                  }
                  setDomainError(null);
                  update("domains", [...form.domains, domain]);
                  setDomainInput("");
                }}
              >
                <Field className="min-w-48 flex-1" data-invalid={domainError !== null || undefined}>
                  <FieldLabel htmlFor="domain">{t("statusPageEditor.domains")}</FieldLabel>
                  <Input
                    id="domain"
                    name="domain"
                    autoCapitalize="off"
                    autoCorrect="off"
                    spellCheck={false}
                    placeholder={t("statusPageEditor.domainPlaceholder")}
                    aria-invalid={domainError !== null || undefined}
                    value={domainInput}
                    onChange={(event) => {
                      setDomainInput(event.target.value);
                      setDomainError(null);
                    }}
                  />
                  {domainError === "duplicate" ? (
                    <FieldErrorMessage>{t("statusPageEditor.domainDuplicate")}</FieldErrorMessage>
                  ) : domainError === "invalid" || (domainInput.trim() !== "" && !isBareHostname(domainInput)) ? (
                    <FieldErrorMessage>{t("statusPageEditor.domainInvalid")}</FieldErrorMessage>
                  ) : (
                    <FieldDescription>{t("statusPageEditor.domainHint")}</FieldDescription>
                  )}
                </Field>
                <Button type="submit" variant="outline">
                  <Plus />
                  {t("statusPageEditor.addDomain")}
                </Button>
              </form>

              {form.domains.map((domain) => (
                <div
                  key={domain}
                  className="flex items-center justify-between gap-3 rounded-xl px-3 py-2 ring-1 ring-border/60"
                >
                  <span className="font-mono text-xs">{domain}</span>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className={DANGER_ACTION}
                    aria-label={t("statusPageEditor.removeDomain")}
                    onClick={() =>
                      update(
                        "domains",
                        form.domains.filter((value) => value !== domain),
                      )
                    }
                  >
                    <Trash2 />
                  </Button>
                </div>
              ))}
            </CardContent>
          </Panel>
        </TabsContent>

        <TabsContent value="analytics" keepMounted>
          <Panel>
            <CardHeader>
              <CardTitle>{t("statusPageEditor.tab.analytics")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <Field>
                <FieldLabel htmlFor="analytics-type">{t("statusPageEditor.analyticsType")}</FieldLabel>
                <Select
                  value={form.analyticsType || NONE}
                  onValueChange={(value) =>
                    update("analyticsType", (value === NONE ? "" : value) as StatusPageAnalyticsType)
                  }
                >
                  <SelectTrigger id="analytics-type">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>{t("statusPageEditor.analyticsNone")}</SelectItem>
                    {ANALYTICS.map((type) => (
                      <SelectItem key={type} value={type}>
                        <span className="flex items-center gap-2">
                          <ProviderIcon type={type} />
                          {providerLabel(type)}
                        </span>
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              {form.analyticsType ? (
                <>
                  <Field>
                    <FieldLabel htmlFor="analytics-id">{t("statusPageEditor.analyticsId")}</FieldLabel>
                    <Input
                      id="analytics-id"
                      className="font-mono"
                      placeholder={t("statusPageEditor.analyticsIdPlaceholder")}
                      value={form.analyticsId}
                      onChange={(event) => update("analyticsId", event.target.value)}
                    />
                  </Field>
                  {form.analyticsType !== "google" ? (
                    <Field>
                      <FieldLabel htmlFor="analytics-script">{t("statusPageEditor.analyticsScriptUrl")}</FieldLabel>
                      <Input
                        id="analytics-script"
                        className="font-mono"
                        placeholder={t("statusPageEditor.analyticsScriptPlaceholder")}
                        value={form.analyticsScriptUrl}
                        onChange={(event) => update("analyticsScriptUrl", event.target.value)}
                      />
                      <FieldDescription>{t("statusPageEditor.analyticsScriptHint")}</FieldDescription>
                    </Field>
                  ) : null}
                </>
              ) : null}
            </CardContent>
          </Panel>
        </TabsContent>

        <TabsContent value="preview">
          <Panel>
            <CardHeader className="flex items-center justify-between">
              <CardTitle>{t("statusPageEditor.tab.preview")}</CardTitle>
              <a
                href={`/status/${form.slug}`}
                target="_blank"
                rel="noopener noreferrer"
                className="flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground"
              >
                <ExternalLink className="size-3.5" />
                {t("statusPageEditor.openInNewTab")}
              </a>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <p className="text-xs text-muted-foreground">{t("statusPageEditor.previewHint")}</p>
              {dirty ? (
                <p className="flex items-center gap-2 rounded-xl bg-degraded-soft px-3.5 py-2.5 text-xs text-degraded ring-1 ring-degraded/25">
                  {t("statusPageEditor.previewSavedOnly")}
                </p>
              ) : null}
              <div className="relative">
                <iframe
                  title={t("statusPageEditor.tab.preview")}
                  src={`/status/${form.slug}`}
                  sandbox="allow-scripts"
                  className="h-[38rem] w-full rounded-xl ring-1 ring-border/60"
                />
                {dirty ? (
                  <span className="absolute top-3 right-3">
                    <Chip variant="brand">{t("statusPageEditor.unsavedBadge")}</Chip>
                  </span>
                ) : null}
              </div>
            </CardContent>
          </Panel>
        </TabsContent>
      </Tabs>

      <div className="sticky bottom-4 z-10 flex items-center justify-between gap-3 rounded-2xl bg-card px-4 py-3 shadow-lg ring-1 ring-border/60">
        <span className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
          {dirty ? (
            <>
              <span className="size-2 shrink-0 rounded-full bg-degraded" aria-hidden />
              <span className="truncate">{t("statusPageEditor.unsavedBadge")}</span>
            </>
          ) : (
            <span className="truncate">{form.title}</span>
          )}
        </span>
        <Button onClick={() => void save()} disabled={saving || !dirty}>
          <Save />
          {t("action.save")}
          {dirty ? <span className="size-1.5 rounded-full bg-current" aria-hidden /> : null}
        </Button>
      </div>
    </>
  );
}

function SortableGroup({
  id,
  label,
  children,
}: {
  id: string;
  label: string;
  children: (handle: ReactNode) => ReactNode;
}) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id });
  return (
    <div
      ref={setNodeRef}
      style={{ transform: CSS.Transform.toString(transform), transition }}
      className={cn(isDragging && "opacity-60")}
    >
      {children(
        <button
          type="button"
          {...attributes}
          {...listeners}
          aria-label={label}
          className="cursor-grab text-muted-foreground hover:text-foreground"
        >
          <GripVertical className="size-4" />
        </button>,
      )}
    </div>
  );
}

function GroupCard({
  group,
  handle,
  monitors,
  usedMonitorIds,
  usedByOtherGroups,
  onChange,
  onRemove,
}: {
  group: DraftGroup;
  handle: ReactNode;
  monitors: Monitor[];
  usedMonitorIds: number[];
  usedByOtherGroups: Array<{ monitorId: number; groupName: string }>;
  onChange: (group: DraftGroup) => void;
  onRemove: () => void;
}) {
  const { t } = useI18n();
  const available = monitors.filter((monitor) => !usedMonitorIds.includes(monitor.id));
  const byId = useMemo(() => new Map(monitors.map((monitor) => [monitor.id, monitor])), [monitors]);

  const setMonitors = (monitors: DraftMonitor[]) => onChange({ ...group, monitors });

  const addMonitor = (monitorId: number) => {
    setMonitors([...group.monitors, { key: nextKey("monitor"), monitorId, customName: "", linkUrl: "" }]);
  };

  return (
    <Panel className="gap-3">
      <CardHeader className="flex flex-wrap items-center gap-3">
        {handle}
        <Input
          className="max-w-64"
          aria-label={t("statusPageEditor.groupNameLabel")}
          placeholder={t("statusPageEditor.groupName")}
          value={group.name}
          onChange={(event) => onChange({ ...group, name: event.target.value })}
        />
        <label className="flex items-center gap-2 text-xs">
          <Checkbox
            checked={group.visible}
            onCheckedChange={(checked) => onChange({ ...group, visible: checked === true })}
          />
          {t("statusPageEditor.groupVisible")}
        </label>
        <div className="ml-auto flex items-center gap-1">
          <Button
            variant="ghost"
            size="icon-sm"
            className={DANGER_ACTION}
            aria-label={t("statusPageEditor.removeGroup")}
            onClick={onRemove}
          >
            <Trash2 />
          </Button>
        </div>
      </CardHeader>

      <CardContent className="flex flex-col gap-2">
        {group.monitors.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t("statusPageEditor.emptyGroup")}</p>
        ) : null}

        {group.monitors.map((entry, position) => (
          <div key={entry.key} className="flex flex-wrap items-center gap-2 rounded-xl px-3 py-2 ring-1 ring-border/60">
            <span className="min-w-32 flex-1 truncate text-sm">
              {byId.get(entry.monitorId)?.name ?? `#${entry.monitorId}`}
            </span>
            <Input
              className="w-full min-w-0 flex-1 sm:w-48 sm:flex-none"
              aria-label={t("statusPageEditor.monitorNameLabel")}
              placeholder={t("statusPageEditor.monitorName")}
              value={entry.customName}
              onChange={(event) =>
                setMonitors(
                  group.monitors.map((item) =>
                    item.key === entry.key ? { ...item, customName: event.target.value } : item,
                  ),
                )
              }
            />
            <Input
              className="w-full min-w-0 flex-1 font-mono text-xs sm:w-56 sm:flex-none"
              aria-label={t("statusPageEditor.monitorLinkLabel")}
              placeholder={t("statusPageEditor.monitorLink")}
              value={entry.linkUrl}
              onChange={(event) =>
                setMonitors(
                  group.monitors.map((item) =>
                    item.key === entry.key ? { ...item, linkUrl: event.target.value } : item,
                  ),
                )
              }
            />
            <div className="flex items-center gap-1">
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={position === 0}
                aria-label={t("statusPageEditor.moveUp")}
                onClick={() => setMonitors(arrayMove(group.monitors, position, position - 1))}
              >
                <ArrowUp />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={position === group.monitors.length - 1}
                aria-label={t("statusPageEditor.moveDown")}
                onClick={() => setMonitors(arrayMove(group.monitors, position, position + 1))}
              >
                <ArrowDown />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                className={DANGER_ACTION}
                aria-label={t("statusPageEditor.removeMonitor")}
                onClick={() => setMonitors(group.monitors.filter((item) => item.key !== entry.key))}
              >
                <Trash2 />
              </Button>
            </div>
          </div>
        ))}

        {monitors.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t("statusPageEditor.noMonitors")}</p>
        ) : available.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t("statusPageEditor.noMonitorsLeft")}</p>
        ) : (
          // Nothing is ever selected in this picker: picking an option moves the
          // monitor into the group, so the key remounts it back to its label.
          <Select key={group.monitors.length} onValueChange={(value) => addMonitor(Number(value))}>
            <SelectTrigger className="min-w-48 max-w-64" aria-label={t("statusPageEditor.addMonitor")}>
              <Plus className="size-4 text-muted-foreground" />
              <SelectValue placeholder={t("statusPageEditor.addMonitor")} />
            </SelectTrigger>
            <SelectContent>
              {available.map((monitor) => (
                <SelectItem key={monitor.id} value={String(monitor.id)}>
                  {monitor.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        {usedByOtherGroups.length > 0 ? (
          <p className="text-xs text-muted-foreground">
            {usedByOtherGroups
              .map(
                (used) =>
                  `${byId.get(used.monitorId)?.name ?? `#${used.monitorId}`} — ${t("monitors.usedInGroup", { group: used.groupName })}`,
              )
              .join("; ")}
          </p>
        ) : null}
      </CardContent>
    </Panel>
  );
}
