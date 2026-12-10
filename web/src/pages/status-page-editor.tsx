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
import { ArrowDown, ArrowUp, ExternalLink, GripVertical, Plus, Save, Trash2, Upload } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ChangeEvent, type ReactNode } from "react";
import { AnnouncementsPanel } from "@/components/announcements-panel";
import { Panel } from "@/components/panel";
import { ErrorBlock, LoadingBlock, PageHeader } from "@/components/states";
import { Button } from "@/components/ui/button";
import { CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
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
    setSaving(true);
    try {
      const saved = await api.updateStatusPage(id, { ...form, groups: fromDraftGroups(groups) });
      cacheStatusPage(queryClient, saved);
      setForm(toStatusPageInput(saved));
      setGroups(toDraftGroups(saved));
      setHasLogo(saved.hasLogo);
      setHasPassword(saved.hasPassword);
      setLogoVersion(saved.updatedAt);
      setDirty(false);
      toast(t("state.saved"));
    } catch (cause) {
      toast.error(errorMessage(cause));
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
      toast.error(errorMessage(cause));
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
      toast.error(errorMessage(cause));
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
  const selectedProbes = scopeProbes(form.probeScope);

  return (
    <>
      <PageHeader
        title={t("statusPageEditor.title")}
        description={form.title}
        actions={
          <>
            <RouteLink
              route={{ name: "status-pages" }}
              className="text-sm text-muted-foreground hover:text-foreground"
              onClick={(event) => {
                if (dirty && !window.confirm(t("statusPageEditor.unsaved"))) event.preventDefault();
              }}
            >
              {t("statusPageEditor.back")}
            </RouteLink>
            <Button onClick={() => void save()} disabled={saving || !dirty}>
              <Save />
              {t("action.save")}
            </Button>
          </>
        }
      />

      <Tabs defaultValue="general" className="gap-4">
        <TabsList
          variant="line"
          className="w-full justify-start overflow-x-auto border-b border-border/60 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        >
          {(
            ["general", "access", "appearance", "monitors", "incidents", "domains", "analytics", "preview"] as const
          ).map((tab) => (
            <TabsTrigger key={tab} value={tab} className="flex-none">
              {t(`statusPageEditor.tab.${tab}`)}
            </TabsTrigger>
          ))}
        </TabsList>

        <TabsContent value="general">
          <Panel>
            <CardHeader>
              <CardTitle>{t("statusPageEditor.tab.general")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <Field>
                <FieldLabel htmlFor="page-title">{t("statusPageEditor.pageTitle")}</FieldLabel>
                <Input id="page-title" value={form.title} onChange={(event) => update("title", event.target.value)} />
              </Field>
              <Field>
                <FieldLabel htmlFor="page-slug">{t("statusPageEditor.slug")}</FieldLabel>
                <Input
                  id="page-slug"
                  className="font-mono"
                  value={form.slug}
                  onChange={(event) => update("slug", event.target.value)}
                />
                <FieldDescription>{t("statusPages.slugHint", { slug: form.slug || "example" })}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="page-description">{t("statusPageEditor.description")}</FieldLabel>
                <Textarea
                  id="page-description"
                  rows={4}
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
                  value={form.footerText}
                  onChange={(event) => update("footerText", event.target.value)}
                />
                <FieldDescription>{t("statusPageEditor.markdownHint")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="page-rss">{t("statusPageEditor.rssTitle")}</FieldLabel>
                <Input
                  id="page-rss"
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
                  </SelectContent>
                </Select>
                <FieldDescription>{t("statusPageEditor.languageHint")}</FieldDescription>
              </Field>
            </CardContent>
          </Panel>
        </TabsContent>

        <TabsContent value="access">
          <Panel>
            <CardHeader>
              <CardTitle>{t("statusPageEditor.tab.access")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <p className="text-xs font-medium">{t("statusPageEditor.published")}</p>
                  <p className="text-xs text-muted-foreground">{t("statusPageEditor.publishedHint")}</p>
                </div>
                <Switch checked={form.published} onCheckedChange={(checked) => update("published", checked)} />
              </div>
              <div className="flex items-center justify-between gap-3">
                <span className="text-xs font-medium">{t("statusPageEditor.indexing")}</span>
                <Switch
                  checked={form.searchEngineIndex}
                  onCheckedChange={(checked) => update("searchEngineIndex", checked)}
                />
              </div>
              <Field>
                <FieldLabel htmlFor="page-password">{t("statusPageEditor.password")}</FieldLabel>
                <Input
                  id="page-password"
                  type="password"
                  autoComplete="new-password"
                  value={form.password}
                  onChange={(event) => update("password", event.target.value)}
                />
                <FieldDescription>
                  {hasPassword ? `${t("statusPageEditor.passwordSet")} ` : ""}
                  {t("statusPageEditor.passwordHint")}
                </FieldDescription>
              </Field>
              {hasPassword ? (
                <div className="flex items-center justify-between gap-3">
                  <span className="text-xs font-medium">{t("statusPageEditor.clearPassword")}</span>
                  <Switch
                    checked={form.clearPassword}
                    onCheckedChange={(checked) => update("clearPassword", checked)}
                  />
                </div>
              ) : null}
            </CardContent>
          </Panel>
        </TabsContent>

        <TabsContent value="appearance">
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
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NONE}>{t("statusPageEditor.builtInTheme")}</SelectItem>
                      {themes.map((plugin) => (
                        <SelectItem key={plugin.id} value={plugin.id}>
                          {plugin.id}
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
                <FieldDescription>{t("statusPageEditor.logoHint")}</FieldDescription>
              </Field>

              <div className="grid gap-3 sm:grid-cols-3">
                <Field>
                  <FieldLabel htmlFor="page-refresh">{t("statusPageEditor.refresh")}</FieldLabel>
                  <Input
                    id="page-refresh"
                    type="number"
                    min={0}
                    value={form.autoRefreshSec}
                    onChange={(event) => update("autoRefreshSec", Number(event.target.value))}
                  />
                  <FieldDescription>{t("statusPageEditor.refreshHint")}</FieldDescription>
                </Field>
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
                      min={1}
                      max={365}
                      value={form.barDays}
                      onChange={(event) => update("barDays", Number(event.target.value))}
                    />
                  </Field>
                ) : null}
              </div>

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

              <Field>
                <FieldLabel htmlFor="page-css">{t("statusPageEditor.customCss")}</FieldLabel>
                <Textarea
                  id="page-css"
                  rows={6}
                  className="font-mono text-xs"
                  value={form.customCss}
                  onChange={(event) => update("customCss", event.target.value)}
                />
              </Field>

              {(
                [
                  ["showTags", "statusPageEditor.showTags"],
                  ["showPoweredBy", "statusPageEditor.showPoweredBy"],
                  ["showCertificateExpiry", "statusPageEditor.showCertExpiry"],
                  ["showOnlyLastHeartbeat", "statusPageEditor.showLastHeartbeat"],
                ] as const
              ).map(([key, label]) => (
                <div key={key} className="flex items-center justify-between gap-3">
                  <span className="text-xs font-medium">{t(label)}</span>
                  <Switch checked={form[key]} onCheckedChange={(checked) => update(key, checked)} />
                </div>
              ))}
            </CardContent>
          </Panel>
        </TabsContent>

        <TabsContent value="monitors">
          <div className="flex flex-col gap-3">
            <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onGroupDragEnd}>
              <SortableContext items={groups.map((group) => group.key)} strategy={verticalListSortingStrategy}>
                {groups.map((group, index) => (
                  <SortableGroup key={group.key} id={group.key} label={t("statusPageEditor.groupName")}>
                    {(handle) => (
                      <GroupCard
                        group={group}
                        index={index}
                        total={groups.length}
                        handle={handle}
                        monitors={monitors.data ?? []}
                        usedMonitorIds={groups.flatMap((entry) => entry.monitors.map((monitor) => monitor.monitorId))}
                        onChange={(next) =>
                          changeGroups(groups.map((entry) => (entry.key === group.key ? next : entry)))
                        }
                        onMove={(delta) => {
                          const to = index + delta;
                          if (to < 0 || to >= groups.length) return;
                          changeGroups(arrayMove(groups, index, to));
                        }}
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

        <TabsContent value="incidents">
          <AnnouncementsPanel pageId={id} />
        </TabsContent>

        <TabsContent value="domains">
          <Panel>
            <CardHeader>
              <CardTitle>{t("statusPageEditor.domains")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <form
                className="flex flex-wrap items-start gap-2"
                onSubmit={(event) => {
                  event.preventDefault();
                  const input = event.currentTarget.elements.namedItem("domain") as HTMLInputElement;
                  const domain = input.value.trim().toLowerCase();
                  if (domain === "" || form.domains.includes(domain)) return;
                  update("domains", [...form.domains, domain]);
                  input.value = "";
                }}
              >
                <Field className="min-w-48 flex-1">
                  <Input
                    id="domain"
                    name="domain"
                    aria-label={t("statusPageEditor.domains")}
                    placeholder={t("statusPageEditor.domainPlaceholder")}
                  />
                  <FieldDescription>{t("statusPageEditor.domainHint")}</FieldDescription>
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

        <TabsContent value="analytics">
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
                        {type}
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
                        placeholder="https://analytics.example.com/script.js"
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
              <iframe
                title={t("statusPageEditor.tab.preview")}
                src={`/status/${form.slug}`}
                className="h-[38rem] w-full rounded-xl ring-1 ring-border/60"
              />
            </CardContent>
          </Panel>
        </TabsContent>
      </Tabs>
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
  index,
  total,
  handle,
  monitors,
  usedMonitorIds,
  onChange,
  onMove,
  onRemove,
}: {
  group: DraftGroup;
  index: number;
  total: number;
  handle: ReactNode;
  monitors: Monitor[];
  usedMonitorIds: number[];
  onChange: (group: DraftGroup) => void;
  onMove: (delta: number) => void;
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
            disabled={index === 0}
            aria-label={t("statusPageEditor.moveUp")}
            onClick={() => onMove(-1)}
          >
            <ArrowUp />
          </Button>
          <Button
            variant="ghost"
            size="icon-sm"
            disabled={index === total - 1}
            aria-label={t("statusPageEditor.moveDown")}
            onClick={() => onMove(1)}
          >
            <ArrowDown />
          </Button>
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
              className="w-48"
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
              className="w-56 font-mono text-xs"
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
      </CardContent>
    </Panel>
  );
}
