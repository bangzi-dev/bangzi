// Pure helpers for the app submission form: the section list, its
// completeness rules and the option catalogues the segmented controls offer.
//
// The completeness rules here mirror the server's (model.AppListing in Go)
// exactly, so the form's navigation checks agree with the publish gate:
// about needs a name, tagline, developer and an 80+ character description;
// media needs an icon and at least one screenshot; distribution needs a
// website; pricing needs all three answers; categories need 1-3 picks with
// exactly one main; badge needs a chosen theme. Alternatives, social links
// and the deal are optional and never block publishing.

import type { AppListing, AppListingInput, AppListingSection } from "./types";

export const APP_SECTIONS: ReadonlyArray<{ id: AppListingSection; label: string; required: boolean }> = [
  { id: "about", label: "About the app", required: true },
  { id: "media", label: "Icon and screenshots", required: true },
  { id: "distribution", label: "Where to get it", required: true },
  { id: "pricing", label: "Price and requirements", required: true },
  { id: "categories", label: "Categories", required: true },
  { id: "alternatives", label: "An alternative to", required: false },
  { id: "social", label: "Social links", required: false },
  { id: "deal", label: "Discount", required: false },
  { id: "badge", label: "Badge", required: true },
];

export const REQUIRED_APP_SECTIONS = APP_SECTIONS.filter((section) => section.required);

export const APP_NAME_MAX = 40;
export const APP_TAGLINE_MAX = 60;
export const APP_DESCRIPTION_MAX = 4000;
export const APP_DESCRIPTION_MIN = 80;
export const APP_DISCOUNT_MAX = 20;
export const APP_MAX_CATEGORIES = 3;
export const APP_MAX_SCREENSHOTS = 10;

export const PRICING_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
  { value: "free", label: "Free" },
  { value: "freemium", label: "Freemium" },
  { value: "one_time", label: "One-time purchase" },
  { value: "subscription", label: "Subscription" },
];

/** Device types a listing can declare support for (toggleable chips). */
export const DEVICE_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
  { value: "phone", label: "Phone" },
  { value: "tablet", label: "Tablet" },
  { value: "pc", label: "PC / 2-in-1" },
  { value: "wearable", label: "Wearable" },
  { value: "tv", label: "Smart TV" },
  { value: "car", label: "Car" },
];

/** The social fields the form offers, in display order, with the placeholder each shows empty. */
export const SOCIAL_PLATFORMS: ReadonlyArray<{ platform: string; label: string; placeholder: string }> = [
  { platform: "x", label: "X", placeholder: "@yourapp" },
  { platform: "bluesky", label: "Bluesky", placeholder: "yourapp.bsky.social" },
  { platform: "threads", label: "Threads", placeholder: "@yourapp" },
  { platform: "mastodon", label: "Mastodon", placeholder: "https://mastodon.social/@yourapp" },
  { platform: "discord", label: "Discord", placeholder: "https://discord.gg/…" },
  { platform: "youtube", label: "YouTube", placeholder: "https://youtube.com/@yourapp" },
  { platform: "github", label: "GitHub", placeholder: "https://github.com/yourapp" },
];

export function emptyAppListingInput(): AppListingInput {
  return {
    name: "",
    tagline: "",
    description: "",
    developer: "",
    videoUrl: "",
    website: "",
    appgalleryUrl: "",
    pricing: "",
    languages: [],
    devices: [],
    isOpenSource: false,
    githubUrl: "",
    worksOffline: false,
    discountOffer: "",
    discountCode: "",
    discountEndsOn: "",
    badgeEnabled: true,
    badgeTheme: "auto",
    categoryIds: [],
    mainCategoryId: 0,
    alternativeIds: [],
    socialLinks: [],
  };
}

export function toAppListingInput(app: AppListing): AppListingInput {
  return {
    name: app.name,
    tagline: app.tagline,
    description: app.description,
    developer: app.developer,
    videoUrl: app.videoUrl,
    website: app.website,
    appgalleryUrl: app.appgalleryUrl,
    pricing: app.pricing,
    languages: [...app.languages],
    devices: [...app.devices],
    isOpenSource: app.isOpenSource,
    githubUrl: app.githubUrl,
    worksOffline: app.worksOffline,
    discountOffer: app.discountOffer,
    discountCode: app.discountCode,
    discountEndsOn: app.discountEndsOn,
    badgeEnabled: app.badgeEnabled,
    badgeTheme: app.badgeTheme,
    categoryIds: app.categories.map((category) => category.id),
    mainCategoryId: app.categories.find((category) => category.isMain)?.id ?? 0,
    alternativeIds: app.alternatives.map((alternative) => alternative.id),
    socialLinks: app.socialLinks.map((link) => ({ platform: link.platform, value: link.value })),
  };
}

/** The slug the server will derive from a name, shown as a hint while typing. */
export function appSlug(name: string): string {
  const slug = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 63)
    .replace(/-+$/g, "");
  return slug === "" ? "app" : slug;
}

export type AppMediaState = { hasIcon: boolean; screenshotCount: number };

/** Section completeness of a draft, mirroring the server's publish gate. */
export function appSectionStatus(input: AppListingInput, media: AppMediaState): Record<AppListingSection, boolean> {
  // The form always keeps mainCategoryId in sync; the server falls back to
  // the first category when it is 0, so mirror that here.
  const mainId = input.mainCategoryId !== 0 ? input.mainCategoryId : input.categoryIds[0];
  const mains = input.categoryIds.filter((id) => id === mainId).length;
  return {
    about:
      input.name.trim() !== "" &&
      input.tagline.trim() !== "" &&
      input.developer.trim() !== "" &&
      [...input.description.trim()].length >= APP_DESCRIPTION_MIN,
    media: media.hasIcon && media.screenshotCount >= 1,
    distribution: input.website.trim() !== "",
    pricing: input.pricing !== "",
    categories:
      input.categoryIds.length >= 1 &&
      input.categoryIds.length <= APP_MAX_CATEGORIES &&
      mainId !== undefined &&
      mains === 1,
    alternatives: true,
    social: true,
    deal: true,
    badge: input.badgeTheme === "auto" || input.badgeTheme === "light" || input.badgeTheme === "dark",
  };
}

/** How many required sections are complete, for list rows and the publish button. */
export function completedRequiredCount(status: Record<AppListingSection, boolean>): number {
  return REQUIRED_APP_SECTIONS.filter((section) => status[section.id]).length;
}

/** Whether the member deal shows today: paired offer/code, not past its end date (inclusive). */
export function discountActiveNow(
  input: Pick<AppListingInput, "discountOffer" | "discountCode" | "discountEndsOn">,
  now = new Date(),
): boolean {
  if (input.discountOffer.trim() === "" || input.discountCode.trim() === "") return false;
  if (input.discountEndsOn === "") return true;
  const ends = new Date(`${input.discountEndsOn}T00:00:00Z`);
  if (Number.isNaN(ends.getTime())) return false;
  const today = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate());
  return today <= ends.getTime();
}
