// The app submission form: one long page with a sticky section navigation,
// mirroring the reference flow (About, Icon and screenshots, Where to get
// it, Price and requirements, Categories, An alternative to, Social links,
// Discount, Badge). Drafts autosave as they are typed; the navigation checks
// and the publish gate share one completeness rule (lib/app-listing).
//
// The copy here is plain English for now, like the reference screenshots;
// moving it behind i18n keys is follow-up work once the form settles.

import {
  BookOpen,
  Bot,
  Briefcase,
  CalendarCheck,
  ClipboardPaste,
  Compass,
  Copy,
  Eye,
  Gamepad2,
  HardDrive,
  HeartPulse,
  MessagesSquare,
  Music,
  PenTool,
  RefreshCcw,
  Rocket,
  Search,
  Tag,
  Trash2,
  Upload,
  X,
  Zap,
  ChevronLeft,
  ChevronRight,
  type LucideIcon,
} from "lucide-react";
import { useEffect, useRef, useState, type ChangeEvent, type ReactNode } from "react";
import { TagsField } from "@/components/tags-field";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import { ErrorBlock, LoadingBlock } from "@/components/states";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { Chip } from "@/components/chip";
import { api } from "@/lib/api";
import {
  APP_DISCOUNT_MAX,
  APP_MAX_CATEGORIES,
  APP_MAX_SCREENSHOTS,
  APP_NAME_MAX,
  APP_SECTIONS,
  APP_TAGLINE_MAX,
  DEVICE_OPTIONS,
  PRICING_OPTIONS,
  SOCIAL_PLATFORMS,
  appSectionStatus,
  discountActiveNow,
  emptyAppListingInput,
  toAppListingInput,
} from "@/lib/app-listing";
import { navigate, routeHref } from "@/lib/router";
import { RouteLink } from "@/components/route-link";
import type { AppAlternativeRef, AppListing, AppListingInput, AppListingSection, AppScreenshotMeta } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { cacheApp, invalidateAppsQueries, useAppCategoriesQuery, useAppQuery } from "@/lib/queries/apps";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

/** Category icon names (seeded in the migration) to lucide components. */
const CATEGORY_ICONS: Record<string, LucideIcon> = {
  bot: Bot,
  "messages-square": MessagesSquare,
  "refresh-ccw": RefreshCcw,
  "book-open": BookOpen,
  compass: Compass,
  briefcase: Briefcase,
  "hard-drive": HardDrive,
  "clipboard-paste": ClipboardPaste,
  "pen-tool": PenTool,
  "gamepad-2": Gamepad2,
  "heart-pulse": HeartPulse,
  music: Music,
  zap: Zap,
  "calendar-check": CalendarCheck,
};

function CategoryIcon({ name }: { name: string }) {
  const Icon = CATEGORY_ICONS[name] ?? Tag;
  return <Icon className="size-3.5" />;
}

type MediaState = { hasIcon: boolean; screenshots: AppScreenshotMeta[] };

export function AppSubmitPage({ id }: { id: number }) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const query = useAppQuery(id);
  const categories = useAppCategoriesQuery();

  const [listingId, setListingId] = useState(id);
  const [slug, setSlug] = useState("");
  const [status, setStatus] = useState<AppListing["status"]>("draft");
  const [form, setForm] = useState<AppListingInput>(emptyAppListingInput);
  const [media, setMedia] = useState<MediaState>({ hasIcon: false, screenshots: [] });
  const [alternativesMeta, setAlternativesMeta] = useState<AppAlternativeRef[]>([]);
  const [iconVersion, setIconVersion] = useState<string | undefined>(undefined);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [activeSection, setActiveSection] = useState<AppListingSection>("about");

  const dirtyRef = useRef(false);
  useEffect(() => {
    dirtyRef.current = dirty;
  }, [dirty]);
  const savedJSONRef = useRef("");

  // Adopt server state only while the draft is clean, so a background
  // refetch never clobbers typing (the status page editor's rule).
  useEffect(() => {
    if (id === 0 || !query.data || dirtyRef.current) return;
    adopt(query.data);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id, query.data]);

  const adopt = (saved: AppListing) => {
    setForm(toAppListingInput(saved));
    setMedia({ hasIcon: saved.hasIcon, screenshots: saved.screenshots });
    setAlternativesMeta(saved.alternatives);
    setSlug(saved.slug);
    setStatus(saved.status);
    setIconVersion(saved.updatedAt);
    savedJSONRef.current = JSON.stringify(toAppListingInput(saved));
    setDirty(false);
  };

  const update = (patch: Partial<AppListingInput>) => {
    setForm((current) => ({ ...current, ...patch }));
    setDirty(true);
  };

  const payload = (draft: AppListingInput): AppListingInput => ({
    ...draft,
    socialLinks: draft.socialLinks.filter((link) => link.value.trim() !== ""),
  });

  const saveNow = async (): Promise<number> => {
    const body = payload(form);
    const bodyJSON = JSON.stringify(body);
    setSaving(true);
    try {
      let saved: AppListing;
      if (listingId === 0) {
        saved = await api.createApp(body);
        setListingId(saved.id);
        // Replace (not push) so Back does not return to a phantom create page.
        window.history.replaceState(null, "", routeHref({ name: "app", id: saved.id }));
        window.dispatchEvent(new HashChangeEvent("hashchange"));
      } else {
        saved = await api.updateApp(listingId, body);
      }
      cacheApp(queryClient, saved);
      void invalidateAppsQueries(queryClient);
      setSlug(saved.slug);
      setStatus(saved.status);
      setIconVersion(saved.updatedAt);
      setMedia({ hasIcon: saved.hasIcon, screenshots: saved.screenshots });
      setAlternativesMeta((current) => mergeAlternatives(current, saved.alternatives));
      savedJSONRef.current = bodyJSON;
      // Only clear dirty when nothing changed while the save was in flight.
      if (JSON.stringify(payload(form)) === bodyJSON) {
        setDirty(false);
        dirtyRef.current = false;
      }
      return saved.id;
    } finally {
      setSaving(false);
    }
  };

  // Autosave a few beats after the last keystroke. A nameless create-mode
  // draft is not saved yet: the listing is created by its first real save,
  // which media uploads and publishing also trigger through ensureSaved.
  useEffect(() => {
    if (!dirty || saving) return;
    if (listingId === 0 && form.name.trim() === "") return;
    const timer = setTimeout(() => {
      void saveNow().catch((cause) => {
        toast.error(errorMessage(cause, () => t("state.networkError")));
      });
    }, 900);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dirty, form, listingId, saving]);

  useEffect(() => {
    if (!dirty) return;
    const handler = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", handler);
    return () => window.removeEventListener("beforeunload", handler);
  }, [dirty]);

  // Highlight the section currently in view.
  useEffect(() => {
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            setActiveSection(entry.target.id.replace("app-section-", "") as AppListingSection);
          }
        }
      },
      { rootMargin: "-30% 0px -60% 0px" },
    );
    for (const section of APP_SECTIONS) {
      const element = document.getElementById(`app-section-${section.id}`);
      if (element) observer.observe(element);
    }
    return () => observer.disconnect();
  }, [listingId]);

  const ensureSaved = async (): Promise<number> => {
    if (listingId !== 0 && !dirty) return listingId;
    return saveNow();
  };

  const sectionStatus = appSectionStatus(form, {
    hasIcon: media.hasIcon,
    screenshotCount: media.screenshots.length,
  });
  const missing = APP_SECTIONS.filter((section) => section.required && !sectionStatus[section.id]);
  const canPublish = missing.length === 0 && listingId !== 0;

  const publish = async () => {
    try {
      const savedId = await ensureSaved();
      const saved = await api.publishApp(savedId);
      cacheApp(queryClient, saved);
      void invalidateAppsQueries(queryClient);
      adopt(saved);
      toast.success("Listing published");
    } catch (cause) {
      toast.error(errorMessage(cause, () => "Publishing failed — check the highlighted sections"));
    }
  };

  const remove = async () => {
    setDeleting(true);
    try {
      await api.deleteApp(listingId);
      toast(t("state.deleted"));
      navigate({ name: "apps" });
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setDeleting(false);
      setDeleteOpen(false);
    }
  };

  const uploadIcon = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    try {
      const target = await ensureSaved();
      const saved = await api.uploadAppIcon(target, file);
      cacheApp(queryClient, saved);
      adoptMedia(saved);
      toast.success("Icon saved");
    } catch (cause) {
      toast.error(errorMessage(cause, () => "The icon must be a square PNG of at least 512 x 512"));
    }
  };

  const removeIcon = async () => {
    try {
      await api.deleteAppIcon(listingId);
      setMedia((current) => ({ ...current, hasIcon: false }));
      toast(t("state.deleted"));
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    }
  };

  const uploadScreenshot = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    try {
      const target = await ensureSaved();
      const saved = await api.uploadAppScreenshot(target, file);
      cacheApp(queryClient, saved);
      adoptMedia(saved);
      toast.success("Screenshot added");
    } catch (cause) {
      toast.error(errorMessage(cause, () => "Screenshots must be PNG or JPEG images"));
    }
  };

  const adoptMedia = (saved: AppListing) => {
    setMedia({ hasIcon: saved.hasIcon, screenshots: saved.screenshots });
    setIconVersion(saved.updatedAt);
    setStatus(saved.status);
  };

  const moveScreenshot = async (index: number, direction: -1 | 1) => {
    const next = [...media.screenshots];
    const swapWith = index + direction;
    if (swapWith < 0 || swapWith >= next.length) return;
    [next[index], next[swapWith]] = [next[swapWith], next[index]];
    setMedia((current) => ({ ...current, screenshots: next }));
    try {
      const saved = await api.reorderAppScreenshots(
        listingId,
        next.map((shot) => shot.id),
      );
      adoptMedia(saved);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
      setMedia((current) => ({ ...current, screenshots: media.screenshots }));
    }
  };

  const deleteScreenshot = async (screenshotId: number) => {
    try {
      await api.deleteAppScreenshot(listingId, screenshotId);
      setMedia((current) => ({
        ...current,
        screenshots: current.screenshots.filter((shot) => shot.id !== screenshotId),
      }));
      toast(t("state.deleted"));
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    }
  };

  if (id !== 0 && query.isPending) {
    return (
      <div className="mx-auto max-w-md p-10">
        <LoadingBlock rows={4} />
      </div>
    );
  }
  if (id !== 0 && query.error) {
    return <ErrorBlock error={query.error} onRetry={() => void query.refetch()} />;
  }

  const catalogue = categories.data ?? [];
  const catalogueById = new Map(catalogue.map((category) => [category.id, category]));
  // Selected categories keep their display name even before the catalogue
  // query lands (edit mode adopts names from the listing itself).
  const selectedCategories = form.categoryIds.map((categoryId) => catalogueById.get(categoryId));

  const scrollTo = (sectionId: AppListingSection) => {
    document.getElementById(`app-section-${sectionId}`)?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  return (
    <>
      {/* Header */}
      <div className="mb-6 flex flex-wrap items-center gap-3">
        <RouteLink route={{ name: "apps" }} className="text-sm text-muted-foreground hover:text-foreground">
          ← App listings
        </RouteLink>
        <span className="text-muted-foreground">/</span>
        {media.hasIcon && listingId !== 0 ? (
          <img src={api.appIconURL(listingId, iconVersion)} alt="" className="size-8 rounded-[22%] object-cover" />
        ) : null}
        <h1 className="min-w-0 truncate text-lg font-semibold">{form.name.trim() || "New app"}</h1>
        {slug ? <span className="font-mono text-sm text-muted-foreground">{slug}</span> : null}
        <Badge
          variant={status === "published" ? "default" : "outline"}
          className={cn(status !== "published" && "text-muted-foreground")}
        >
          {status === "published" ? "Published" : status === "pending" ? "In review" : "Draft"}
        </Badge>
        <span className="ml-auto flex items-center gap-2">
          <span className="hidden text-xs text-muted-foreground sm:inline" aria-live="polite">
            {saving ? "Saving…" : dirty ? "Unsaved changes" : listingId !== 0 ? "All changes saved" : ""}
          </span>
          <Button variant="outline" size="sm" onClick={() => setPreviewOpen(true)}>
            <Eye />
            Preview
          </Button>
          <Button
            size="sm"
            disabled={!canPublish}
            title={canPublish ? "Publish this listing" : `Complete first: ${missing.map((s) => s.label).join(", ")}`}
            onClick={() => void publish()}
          >
            <Rocket />
            Publish
          </Button>
        </span>
      </div>

      {/* Mobile section jumps */}
      <div className="mb-6 flex gap-1 overflow-x-auto pb-1 lg:hidden">
        {APP_SECTIONS.map((section) => (
          <button
            key={section.id}
            type="button"
            onClick={() => scrollTo(section.id)}
            className={cn(
              "flex shrink-0 items-center gap-1.5 rounded-full px-3 py-1.5 text-sm whitespace-nowrap",
              activeSection === section.id
                ? "bg-brand-soft font-medium text-brand-ink"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            <SectionMark complete={sectionStatus[section.id]} required={section.required} />
            {section.label}
          </button>
        ))}
      </div>

      <div className="flex items-start gap-10">
        {/* Section navigation */}
        <aside className="sticky top-24 hidden w-56 shrink-0 lg:block">
          <nav className="flex flex-col gap-0.5">
            {APP_SECTIONS.map((section) => (
              <button
                key={section.id}
                type="button"
                onClick={() => scrollTo(section.id)}
                className={cn(
                  "flex items-center gap-2.5 rounded-lg px-3 py-2 text-left text-sm transition-colors",
                  activeSection === section.id
                    ? "bg-muted font-medium text-foreground"
                    : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
                )}
              >
                <SectionMark complete={sectionStatus[section.id]} required={section.required} />
                <span className="truncate">{section.label}</span>
                {!section.required ? <span className="ml-auto text-xs">·</span> : null}
              </button>
            ))}
          </nav>
          {listingId !== 0 ? (
            <button
              type="button"
              onClick={() => setDeleteOpen(true)}
              className="mt-8 flex items-center gap-2 px-3 text-sm text-destructive hover:underline"
            >
              <Trash2 className="size-4" />
              Delete listing
            </button>
          ) : null}
        </aside>

        <div className="min-w-0 flex-1 space-y-16">
          {/* About */}
          <Section id="about" title="About the app">
            <CountedField label="Name" count={form.name.length} max={APP_NAME_MAX} htmlFor="app-name">
              <Input
                id="app-name"
                value={form.name}
                maxLength={APP_NAME_MAX + 20}
                onChange={(e) => update({ name: e.target.value })}
              />
            </CountedField>
            <CountedField
              label="Tagline"
              count={form.tagline.length}
              max={APP_TAGLINE_MAX}
              htmlFor="app-tagline"
              hint="What it does, in one line."
            >
              <Input
                id="app-tagline"
                placeholder="A calm notes app for HarmonyOS"
                value={form.tagline}
                onChange={(e) => update({ tagline: e.target.value })}
              />
            </CountedField>
            <CountedField
              label="Description"
              count={form.description.length}
              max={4000}
              htmlFor="app-description"
              hint="What the app does, who it’s for, and what makes it good on the Mac. At least 80 characters."
            >
              <Textarea
                id="app-description"
                rows={7}
                value={form.description}
                onChange={(e) => update({ description: e.target.value })}
              />
            </CountedField>
            <Field>
              <FieldLabel htmlFor="app-developer">Developer</FieldLabel>
              <Input
                id="app-developer"
                value={form.developer}
                onChange={(e) => update({ developer: e.target.value })}
              />
              <FieldDescription>
                Who makes it, as shown on the page. Change it to your studio or company if that’s who it is.
              </FieldDescription>
              {slug ? null : form.name.trim() ? (
                <FieldDescription>
                  The page address will be <span className="font-mono">/apps/{appSlugPreview(form.name)}</span>.
                </FieldDescription>
              ) : null}
            </Field>
          </Section>

          {/* Icon and screenshots */}
          <Section id="media" title="Icon and screenshots">
            <Field>
              <FieldLabel>Icon</FieldLabel>
              <div className="flex items-start gap-4">
                {media.hasIcon && listingId !== 0 ? (
                  <img
                    src={api.appIconURL(listingId, iconVersion)}
                    alt="App icon"
                    className="size-24 rounded-[22%] object-cover"
                  />
                ) : (
                  <span className="flex size-24 items-center justify-center rounded-[22%] bg-muted text-muted-foreground">
                    <Upload className="size-6" />
                  </span>
                )}
                <div className="space-y-2">
                  <label className="inline-flex">
                    <input type="file" accept="image/png" className="sr-only" onChange={(e) => void uploadIcon(e)} />
                    <span className="inline-flex cursor-pointer items-center rounded-full bg-muted px-3.5 py-1.5 text-sm font-medium hover:bg-accent">
                      {media.hasIcon ? "Replace icon" : "Upload icon"}
                    </span>
                  </label>
                  {media.hasIcon ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="text-destructive"
                      onClick={() => void removeIcon()}
                    >
                      Remove
                    </Button>
                  ) : null}
                  <FieldDescription>
                    A square PNG, at least 512 × 512 and ideally 1024 × 1024: the icon as in your app, filling the
                    image. Up to 10 MB.
                  </FieldDescription>
                </div>
              </div>
            </Field>

            <Field>
              <FieldLabel>
                Screenshots{" "}
                <span className="num font-normal text-muted-foreground">
                  {media.screenshots.length} of {APP_MAX_SCREENSHOTS}
                </span>
              </FieldLabel>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                {media.screenshots.map((shot, index) => (
                  <figure key={shot.id} className="group relative overflow-hidden rounded-xl border border-border">
                    <img
                      src={`${shot.url}?v=${iconVersion ?? ""}`}
                      alt=""
                      className="aspect-[9/16] w-full object-cover"
                    />
                    {index === 0 ? (
                      <span className="absolute top-1.5 left-1.5 rounded-full bg-foreground/80 px-2 py-0.5 text-[11px] font-medium text-background">
                        First
                      </span>
                    ) : null}
                    <span className="absolute right-1.5 bottom-1.5 flex gap-1">
                      <IconButton
                        label="Move earlier"
                        disabled={index === 0}
                        onClick={() => void moveScreenshot(index, -1)}
                      >
                        <ChevronLeft className="size-3.5" />
                      </IconButton>
                      <IconButton
                        label="Move later"
                        disabled={index === media.screenshots.length - 1}
                        onClick={() => void moveScreenshot(index, 1)}
                      >
                        <ChevronRight className="size-3.5" />
                      </IconButton>
                      <IconButton label="Delete screenshot" onClick={() => void deleteScreenshot(shot.id)}>
                        <Trash2 className="size-3.5" />
                      </IconButton>
                    </span>
                  </figure>
                ))}
                {media.screenshots.length < APP_MAX_SCREENSHOTS ? (
                  <label className="flex aspect-[9/16] cursor-pointer flex-col items-center justify-center gap-1 rounded-xl border border-dashed border-border text-muted-foreground hover:border-foreground/40 hover:text-foreground">
                    <input
                      type="file"
                      accept="image/png,image/jpeg"
                      className="sr-only"
                      onChange={(e) => void uploadScreenshot(e)}
                    />
                    <Upload className="size-5" />
                    <span className="text-xs">Add screenshot</span>
                  </label>
                ) : null}
              </div>
              <FieldDescription>
                Captures from a real device or emulator, any size. The first one leads on your app’s page. Up to 10 MB
                each.
              </FieldDescription>
            </Field>

            <Field>
              <FieldLabel htmlFor="app-video">
                Video <span className="font-normal text-muted-foreground">Optional</span>
              </FieldLabel>
              <Input
                id="app-video"
                placeholder="youtube.com/watch?v=…"
                value={form.videoUrl}
                onChange={(e) => update({ videoUrl: e.target.value })}
              />
              <FieldDescription>
                A short demo of the app in use, on YouTube or Vimeo or as an MP4 file, plays on your page before the
                screenshots. A minute or two works best.
              </FieldDescription>
            </Field>
          </Section>

          {/* Where to get it */}
          <Section
            id="distribution"
            title="Where to get it"
            description="Your website, where people get the app, and its AppGallery link if it’s there."
          >
            <Field>
              <FieldLabel htmlFor="app-website">Website</FieldLabel>
              <Input
                id="app-website"
                placeholder="https://yourapp.com"
                value={form.website}
                onChange={(e) => update({ website: e.target.value })}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="app-gallery">
                AppGallery <span className="font-normal text-muted-foreground">Optional</span>
              </FieldLabel>
              <Input
                id="app-gallery"
                placeholder="appgallery.huawei.com/app/…"
                value={form.appgalleryUrl}
                onChange={(e) => update({ appgalleryUrl: e.target.value })}
              />
            </Field>
          </Section>

          {/* Price and requirements */}
          <Section id="pricing" title="Price and requirements">
            <Field>
              <FieldLabel>Pricing</FieldLabel>
              <Segmented
                options={PRICING_OPTIONS}
                value={form.pricing}
                onChange={(value) => update({ pricing: value })}
              />
              <FieldDescription>
                {form.pricing === "free"
                  ? "Free to download and use."
                  : form.pricing === "freemium"
                    ? "Free to use, with paid features or upgrades inside."
                    : form.pricing === "one_time"
                      ? "Paid once, owned outright."
                      : form.pricing === "subscription"
                        ? "Paid on a recurring plan."
                        : "How people pay for the app."}
              </FieldDescription>
            </Field>
            <Field>
              <FieldLabel>
                Supported devices <span className="font-normal text-muted-foreground">Optional</span>
              </FieldLabel>
              <span className="inline-flex flex-wrap gap-1">
                {DEVICE_OPTIONS.map((option) => {
                  const selected = form.devices.includes(option.value);
                  return (
                    <button
                      key={option.value}
                      type="button"
                      aria-pressed={selected}
                      onClick={() =>
                        update({
                          devices: selected
                            ? form.devices.filter((device) => device !== option.value)
                            : [...form.devices, option.value],
                        })
                      }
                      className={cn(
                        "rounded-full px-4 py-2 text-sm transition-colors",
                        selected ? "bg-foreground font-medium text-background" : "bg-muted hover:bg-accent",
                      )}
                    >
                      {option.label}
                    </button>
                  );
                })}
              </span>
              <FieldDescription>The HarmonyOS device types this app runs on.</FieldDescription>
            </Field>
            <TagsField
              id="app-languages"
              label="Languages"
              value={form.languages}
              onChange={(languages) => update({ languages })}
              placeholder="Add another language"
              description="Every language the app itself is in: its menus, settings and help."
            />
            <div className="space-y-3">
              <SwitchRow
                title="Open source"
                description="Open source apps are listed on the Open Source page, with their GitHub stars."
                checked={form.isOpenSource}
                onChange={(checked) => update({ isOpenSource: checked })}
              />
              {form.isOpenSource ? (
                <Field>
                  <FieldLabel htmlFor="app-github">GitHub repository</FieldLabel>
                  <Input
                    id="app-github"
                    placeholder="https://github.com/you/yourapp"
                    value={form.githubUrl}
                    onChange={(e) => update({ githubUrl: e.target.value })}
                  />
                </Field>
              ) : null}
            </div>
            <SwitchRow
              title="Works offline"
              description="Everything it does works without an internet connection. Offline apps are listed on the Offline page."
              checked={form.worksOffline}
              onChange={(checked) => update({ worksOffline: checked })}
            />
          </Section>

          {/* Categories */}
          <Section id="categories" title="Categories">
            <div className="flex flex-wrap gap-2">
              {form.categoryIds.map((categoryId, index) => {
                const category = selectedCategories[index] ?? catalogueById.get(categoryId);
                const isMain = categoryId === form.mainCategoryId || (form.mainCategoryId === 0 && index === 0);
                return (
                  <span
                    key={categoryId}
                    className="inline-flex items-center gap-2 rounded-full bg-muted py-1.5 pr-2 pl-3 text-sm font-medium"
                  >
                    <CategoryIcon name={category?.icon ?? ""} />
                    {category?.name ?? `Category ${categoryId}`}
                    {isMain ? (
                      <span className="rounded-full bg-sky-100 px-2 py-0.5 text-xs font-medium text-sky-700 dark:bg-sky-950 dark:text-sky-300">
                        Main
                      </span>
                    ) : (
                      <button
                        type="button"
                        className="text-xs text-muted-foreground hover:text-foreground hover:underline"
                        onClick={() => update({ mainCategoryId: categoryId })}
                      >
                        Make main
                      </button>
                    )}
                    <button
                      type="button"
                      aria-label={`Remove ${category?.name ?? "category"}`}
                      className="rounded-full opacity-70 transition-opacity hover:opacity-100"
                      onClick={() => {
                        const categoryIds = form.categoryIds.filter((id) => id !== categoryId);
                        update({
                          categoryIds,
                          mainCategoryId:
                            form.mainCategoryId === categoryId ? (categoryIds[0] ?? 0) : form.mainCategoryId,
                        });
                      }}
                    >
                      <X className="size-3.5" />
                    </button>
                  </span>
                );
              })}
            </div>
            {form.categoryIds.length < APP_MAX_CATEGORIES ? (
              <div className="relative">
                <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
                <select
                  aria-label="Add another category"
                  className="flex h-10 w-full rounded-xl border border-input bg-transparent pr-3 pl-9 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
                  value=""
                  onChange={(e) => {
                    const categoryId = Number(e.target.value);
                    if (!categoryId || form.categoryIds.includes(categoryId)) return;
                    update({
                      categoryIds: [...form.categoryIds, categoryId],
                      mainCategoryId: form.mainCategoryId === 0 ? categoryId : form.mainCategoryId,
                    });
                  }}
                >
                  <option value="">Add another category</option>
                  {catalogue
                    .filter((category) => !form.categoryIds.includes(category.id))
                    .map((category) => (
                      <option key={category.id} value={category.id}>
                        {category.name}
                      </option>
                    ))}
                </select>
              </div>
            ) : (
              <FieldDescription>Up to 2 more, when they clearly apply.</FieldDescription>
            )}
          </Section>

          {/* An alternative to */}
          <Section id="alternatives" title="An alternative to" optional>
            <AlternativePicker
              listingId={listingId}
              selected={form.alternativeIds}
              meta={alternativesMeta}
              onChange={(ids, meta) => {
                setAlternativesMeta(meta);
                update({ alternativeIds: ids });
              }}
            />
          </Section>

          {/* Social links */}
          <Section id="social" title="Social links" optional description="Where people can follow the app.">
            <div className="grid gap-x-4 gap-y-5 sm:grid-cols-2">
              {SOCIAL_PLATFORMS.map((platform) => {
                const value = form.socialLinks.find((link) => link.platform === platform.platform)?.value ?? "";
                return (
                  <Field key={platform.platform}>
                    <FieldLabel htmlFor={`social-${platform.platform}`}>{platform.label}</FieldLabel>
                    <Input
                      id={`social-${platform.platform}`}
                      placeholder={platform.placeholder}
                      value={value}
                      onChange={(e) => {
                        const rest = form.socialLinks.filter((link) => link.platform !== platform.platform);
                        update({
                          socialLinks:
                            e.target.value === ""
                              ? rest
                              : [...rest, { platform: platform.platform, value: e.target.value }],
                        });
                      }}
                    />
                  </Field>
                );
              })}
            </div>
          </Section>

          {/* Deal */}
          <Section
            id="deal"
            title="Deal for members"
            optional
            description="A code for people who find your app here, and a reason to pick yours. The offer shows on your card and page, on Deals and in the weekly newsletter; members sign in to see the code."
          >
            <div className="grid gap-x-4 gap-y-5 sm:grid-cols-2">
              <CountedField
                label="The offer"
                count={form.discountOffer.length}
                max={APP_DISCOUNT_MAX}
                htmlFor="deal-offer"
                hint="Just the offer, up to 20 characters: 20% off, or 2 months free. We label it as a members’ deal."
              >
                <Input
                  id="deal-offer"
                  placeholder="20% off"
                  value={form.discountOffer}
                  onChange={(e) => update({ discountOffer: e.target.value })}
                />
              </CountedField>
              <Field>
                <FieldLabel htmlFor="deal-code">Code</FieldLabel>
                <Input
                  id="deal-code"
                  className="font-mono uppercase"
                  placeholder="MACBASE20"
                  value={form.discountCode}
                  onChange={(e) => update({ discountCode: e.target.value.toUpperCase() })}
                />
                <FieldDescription>What people type at checkout. Letters, digits and hyphens.</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="deal-ends">
                  Ends <span className="font-normal text-muted-foreground">Optional</span>
                </FieldLabel>
                <Input
                  id="deal-ends"
                  type="date"
                  value={form.discountEndsOn}
                  onChange={(e) => update({ discountEndsOn: e.target.value })}
                />
                <FieldDescription>
                  The discount comes off your page after this day. Leave it empty if it doesn’t end.
                </FieldDescription>
              </Field>
            </div>
          </Section>

          {/* Badge */}
          <Section
            id="badge"
            title="Badge"
            description="A badge for your own site that links back to your listing here. Pick a theme; the snippet stays the same."
          >
            <SwitchRow
              title="Show the badge"
              description="Embeds we generate for your website or README, linking to this listing."
              checked={form.badgeEnabled}
              onChange={(checked) => update({ badgeEnabled: checked })}
            />
            <Field>
              <FieldLabel>Theme</FieldLabel>
              <Segmented
                options={[
                  { value: "auto", label: "Auto" },
                  { value: "light", label: "Light" },
                  { value: "dark", label: "Dark" },
                ]}
                value={form.badgeTheme}
                onChange={(value) => update({ badgeTheme: value })}
              />
            </Field>
            <BadgePreview
              name={form.name.trim() || "Your app"}
              slug={slug || appSlugPreview(form.name)}
              theme={form.badgeTheme}
              enabled={form.badgeEnabled}
              iconUrl={media.hasIcon && listingId !== 0 ? api.appIconURL(listingId, iconVersion) : undefined}
            />
          </Section>

          {listingId !== 0 ? (
            <div className="border-t border-border pt-6">
              <Button
                variant="ghost"
                className="text-destructive hover:text-destructive"
                onClick={() => setDeleteOpen(true)}
              >
                <Trash2 />
                Delete listing
              </Button>
            </div>
          ) : null}
        </div>
      </div>

      <Dialog open={previewOpen} onOpenChange={setPreviewOpen}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>Preview</DialogTitle>
            <DialogDescription>
              How the public page reads with the current draft. Nothing is published yet.
            </DialogDescription>
          </DialogHeader>
          <AppPreview
            form={form}
            media={media}
            listingId={listingId}
            iconVersion={iconVersion}
            categoryName={(id) => catalogueById.get(id)?.name}
          />
        </DialogContent>
      </Dialog>

      <ConfirmActionDialog
        open={deleteOpen}
        onCancel={() => setDeleteOpen(false)}
        title="Delete listing"
        description="Delete this listing and all of its media? This cannot be undone."
        confirmLabel="Delete listing"
        destructive
        busy={deleting}
        onConfirm={() => void remove()}
      />
    </>
  );
}

function appSlugPreview(name: string): string {
  const slug = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return slug === "" ? "app" : slug;
}

function mergeAlternatives(current: AppAlternativeRef[], incoming: AppAlternativeRef[]): AppAlternativeRef[] {
  const byId = new Map(current.map((alt) => [alt.id, alt]));
  for (const alt of incoming) byId.set(alt.id, alt);
  return incoming.map((alt) => byId.get(alt.id) ?? alt);
}

function SectionMark({ complete, required }: { complete: boolean; required: boolean }) {
  if (complete) {
    return (
      <span className="flex size-4 shrink-0 items-center justify-center rounded-full bg-green-500 text-[10px] font-bold text-white">
        ✓
      </span>
    );
  }
  if (required) {
    return (
      <span className="size-4 shrink-0 rounded-full border-2 border-muted-foreground/40" aria-label="Incomplete" />
    );
  }
  return <span className="size-1.5 shrink-0 rounded-full bg-muted-foreground/60" aria-hidden />;
}

function Section({
  id,
  title,
  description,
  optional = false,
  children,
}: {
  id: AppListingSection;
  title: string;
  description?: string;
  optional?: boolean;
  children: ReactNode;
}) {
  return (
    <section id={`app-section-${id}`} className="scroll-mt-24">
      <h2 className="text-xl font-semibold">
        {title} {optional ? <span className="text-sm font-normal text-muted-foreground">Optional</span> : null}
      </h2>
      {description ? <p className="mt-1.5 text-sm text-muted-foreground">{description}</p> : null}
      <div className="mt-5 space-y-5">{children}</div>
    </section>
  );
}

function CountedField({
  label,
  count,
  max,
  htmlFor,
  hint,
  children,
}: {
  label: string;
  count: number;
  max: number;
  htmlFor: string;
  hint?: string;
  children: ReactNode;
}) {
  return (
    <Field>
      <div className="flex items-baseline justify-between">
        <FieldLabel htmlFor={htmlFor}>{label}</FieldLabel>
        <span className={cn("num text-xs text-muted-foreground", count > max && "text-destructive")}>
          {count} of {max}
        </span>
      </div>
      {children}
      {hint ? <FieldDescription>{hint}</FieldDescription> : null}
    </Field>
  );
}

function Segmented({
  options,
  value,
  onChange,
}: {
  options: ReadonlyArray<{ value: string; label: string }>;
  value: string;
  onChange: (value: never) => void;
}) {
  return (
    <span className="inline-flex flex-wrap gap-1">
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={value === option.value}
          onClick={() => onChange(option.value as never)}
          className={cn(
            "rounded-full px-4 py-2 text-sm transition-colors",
            value === option.value
              ? "bg-foreground font-medium text-background"
              : "bg-muted text-foreground hover:bg-accent",
          )}
        >
          {option.label}
        </button>
      ))}
    </span>
  );
}

function SwitchRow({
  title,
  description,
  checked,
  onChange,
}: {
  title: string;
  description: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div className="flex items-center justify-between gap-4 rounded-2xl bg-muted/50 px-4 py-3.5">
      <div className="min-w-0">
        <p className="text-sm font-medium">{title}</p>
        <p className="text-sm text-muted-foreground">{description}</p>
      </div>
      <Switch checked={checked} onCheckedChange={onChange} aria-label={title} />
    </div>
  );
}

function IconButton({
  label,
  disabled = false,
  onClick,
  children,
}: {
  label: string;
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
      className="flex size-6 items-center justify-center rounded-full bg-foreground/75 text-background transition-opacity hover:bg-foreground disabled:opacity-40"
    >
      {children}
    </button>
  );
}

function AlternativePicker({
  listingId,
  selected,
  meta,
  onChange,
}: {
  listingId: number;
  selected: number[];
  meta: AppAlternativeRef[];
  onChange: (ids: number[], meta: AppAlternativeRef[]) => void;
}) {
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<AppAlternativeRef[]>([]);
  const metaById = new Map(meta.map((alt) => [alt.id, alt]));

  useEffect(() => {
    const trimmed = query.trim();
    if (trimmed === "") {
      setResults([]);
      return;
    }
    const timer = setTimeout(() => {
      void api
        .searchApps(trimmed, listingId)
        .then(setResults)
        .catch(() => setResults([]));
    }, 250);
    return () => clearTimeout(timer);
  }, [query, listingId]);

  const add = (alt: AppAlternativeRef) => {
    if (selected.includes(alt.id)) return;
    onChange([...selected, alt.id], [...meta.filter((entry) => entry.id !== alt.id), alt]);
    setQuery("");
    setResults([]);
  };

  const remove = (id: number) => {
    onChange(
      selected.filter((selectedId) => selectedId !== id),
      meta.filter((entry) => entry.id !== id),
    );
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        {selected.map((id) => (
          <span
            key={id}
            className="inline-flex items-center gap-2 rounded-full bg-muted py-1.5 pr-2 pl-3 text-sm font-medium"
          >
            <span className="flex size-4 items-center justify-center rounded bg-foreground/10 text-[10px] font-semibold uppercase">
              {(metaById.get(id)?.name ?? "?").slice(0, 1)}
            </span>
            {metaById.get(id)?.name ?? `App ${id}`}
            <button
              type="button"
              aria-label={`Remove ${metaById.get(id)?.name ?? "alternative"}`}
              className="rounded-full opacity-70 transition-opacity hover:opacity-100"
              onClick={() => remove(id)}
            >
              <X className="size-3.5" />
            </button>
          </span>
        ))}
        {selected.length === 0 ? (
          <span className="text-sm text-muted-foreground">No alternatives linked yet.</span>
        ) : null}
      </div>
      <div className="relative">
        <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          className="h-10 rounded-xl pl-9"
          placeholder="Search listed apps…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          aria-label="Search listed apps"
        />
        {results.length > 0 ? (
          <div className="absolute inset-x-0 top-full z-10 mt-1 overflow-hidden rounded-xl border border-border bg-popover shadow-lg">
            {results.map((alt) => (
              <button
                key={alt.id}
                type="button"
                className="flex w-full items-center gap-2.5 px-3 py-2 text-left text-sm hover:bg-muted"
                onClick={() => add(alt)}
              >
                <span className="flex size-5 items-center justify-center rounded bg-muted text-[10px] font-semibold uppercase">
                  {alt.name.slice(0, 1)}
                </span>
                <span className="truncate">{alt.name}</span>
                <span className="ml-auto font-mono text-xs text-muted-foreground">{alt.slug}</span>
              </button>
            ))}
          </div>
        ) : null}
      </div>
      <FieldDescription>
        Other listings this app can stand in for. Pick from apps already in the directory.
      </FieldDescription>
    </div>
  );
}

function BadgePreview({
  name,
  slug,
  theme,
  enabled,
  iconUrl,
}: {
  name: string;
  slug: string;
  theme: string;
  enabled: boolean;
  iconUrl?: string;
}) {
  const dark = theme === "dark" || (theme === "auto" && window.matchMedia?.("(prefers-color-scheme: dark)").matches);
  const pageUrl = `https://example.com/apps/${slug}`;
  const html = `<a href="${pageUrl}"><img src="${pageUrl}/badge.svg" alt="${name} listed on Apps" height="40" /></a>`;
  const markdown = `[![${name} listed on Apps](${pageUrl}/badge.svg)](${pageUrl})`;

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast.success("Copied");
    } catch {
      toast.error("Copy failed — select the text manually");
    }
  };

  return (
    <div className="space-y-3">
      <div
        className={cn(
          "inline-flex items-center gap-2.5 rounded-full border px-3.5 py-2",
          dark ? "border-zinc-700 bg-zinc-900 text-zinc-100" : "border-border bg-background text-foreground",
          !enabled && "opacity-40 saturate-0",
        )}
      >
        {iconUrl ? <img src={iconUrl} alt="" className="size-6 rounded-md object-cover" /> : null}
        <span className="text-sm font-medium">{name}</span>
        <span className={cn("text-xs", dark ? "text-zinc-400" : "text-muted-foreground")}>listed on Apps</span>
      </div>
      {enabled ? (
        <>
          <div className="flex items-start gap-2">
            <code className="min-w-0 flex-1 overflow-x-auto rounded-lg bg-muted px-3 py-2 font-mono text-xs">
              {html}
            </code>
            <Button type="button" variant="outline" size="sm" onClick={() => void copy(html)}>
              <Copy />
              HTML
            </Button>
          </div>
          <div className="flex items-start gap-2">
            <code className="min-w-0 flex-1 overflow-x-auto rounded-lg bg-muted px-3 py-2 font-mono text-xs">
              {markdown}
            </code>
            <Button type="button" variant="outline" size="sm" onClick={() => void copy(markdown)}>
              <Copy />
              Markdown
            </Button>
          </div>
        </>
      ) : null}
    </div>
  );
}

function AppPreview({
  form,
  media,
  listingId,
  iconVersion,
  categoryName,
}: {
  form: AppListingInput;
  media: MediaState;
  listingId: number;
  iconVersion?: string;
  categoryName: (id: number) => string | undefined;
}) {
  const dealActive = discountActiveNow(form);
  const paragraphs = form.description.split(/\n\s*\n/).filter((paragraph) => paragraph.trim() !== "");
  return (
    <div className="space-y-5">
      <div className="flex items-start gap-4">
        {media.hasIcon && listingId !== 0 ? (
          <img src={api.appIconURL(listingId, iconVersion)} alt="" className="size-16 rounded-[22%] object-cover" />
        ) : null}
        <div className="min-w-0">
          <h3 className="text-xl font-semibold">{form.name.trim() || "Your app"}</h3>
          <p className="text-sm text-muted-foreground">
            {form.tagline || "Tagline"} · by {form.developer || "the developer"}
          </p>
          <p className="mt-1.5 flex flex-wrap gap-1.5">
            {form.pricing ? (
              <Chip>{PRICING_OPTIONS.find((o) => o.value === form.pricing)?.label ?? form.pricing}</Chip>
            ) : null}
            {form.isOpenSource ? <Chip>Open source</Chip> : null}
            {form.worksOffline ? <Chip>Works offline</Chip> : null}
            {form.devices.map((device) => (
              <Chip key={device}>{DEVICE_OPTIONS.find((o) => o.value === device)?.label ?? device}</Chip>
            ))}
          </p>
        </div>
      </div>

      {dealActive ? (
        <div className="rounded-xl bg-muted px-4 py-3 text-sm">
          <span className="font-medium">{form.discountOffer}</span> — members use code{" "}
          <code className="font-mono font-medium">{form.discountCode}</code>
          {form.discountEndsOn ? <span className="text-muted-foreground"> until {form.discountEndsOn}</span> : null}
        </div>
      ) : null}

      <div className="flex flex-wrap gap-2">
        {form.website ? (
          <Button size="sm" render={<a href={form.website} target="_blank" rel="noopener noreferrer" />}>
            Website
          </Button>
        ) : null}
        {form.appgalleryUrl ? (
          <Button
            size="sm"
            variant="outline"
            render={<a href={form.appgalleryUrl} target="_blank" rel="noopener noreferrer" />}
          >
            AppGallery
          </Button>
        ) : null}
      </div>

      {media.screenshots.length > 0 ? (
        <div className="space-y-2">
          <img
            src={`${media.screenshots[0].url}?v=${iconVersion ?? ""}`}
            alt=""
            className="w-full rounded-xl border border-border object-cover"
          />
          {media.screenshots.length > 1 ? (
            <div className="grid grid-cols-2 gap-2">
              {media.screenshots.slice(1).map((shot) => (
                <img
                  key={shot.id}
                  src={`${shot.url}?v=${iconVersion ?? ""}`}
                  alt=""
                  className="aspect-[9/16] w-full rounded-lg border border-border object-cover"
                />
              ))}
            </div>
          ) : null}
        </div>
      ) : null}

      {paragraphs.length > 0 ? (
        <div className="space-y-3 text-sm leading-relaxed">
          {paragraphs.map((paragraph, index) => (
            <p key={index}>{paragraph}</p>
          ))}
        </div>
      ) : (
        <p className="text-sm text-muted-foreground italic">Your description will appear here.</p>
      )}

      {form.categoryIds.length > 0 ? (
        <p className="flex flex-wrap gap-1.5">
          {form.categoryIds.map((id) => (
            <Chip key={id}>{categoryName(id) ?? `Category ${id}`}</Chip>
          ))}
        </p>
      ) : null}
    </div>
  );
}
