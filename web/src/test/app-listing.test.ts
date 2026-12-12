import { expect, test } from "bun:test";
import {
  appSectionStatus,
  appSlug,
  completedRequiredCount,
  discountActiveNow,
  emptyAppListingInput,
  toAppListingInput,
} from "@/lib/app-listing";
import type { AppListing } from "@/lib/types";

const noMedia = { hasIcon: false, screenshotCount: 0 };

test("an empty draft completes only the badge section", () => {
  const status = appSectionStatus(emptyAppListingInput(), noMedia);
  expect(status.about).toBe(false);
  expect(status.media).toBe(false);
  expect(status.distribution).toBe(false);
  expect(status.pricing).toBe(false);
  expect(status.categories).toBe(false);
  expect(status.badge).toBe(true);
  // Optional sections never block.
  expect(status.alternatives).toBe(true);
  expect(status.social).toBe(true);
  expect(status.deal).toBe(true);
  expect(completedRequiredCount(status)).toBe(1);
});

test("the about section needs 80 description characters", () => {
  const input = emptyAppListingInput();
  input.name = "Mernyx";
  input.tagline = "Editor";
  input.developer = "Aurora Studio";
  input.description = "x".repeat(79);
  expect(appSectionStatus(input, noMedia).about).toBe(false);
  input.description = "x".repeat(80);
  expect(appSectionStatus(input, noMedia).about).toBe(true);
});

test("categories need one main among at most three picks", () => {
  const input = emptyAppListingInput();
  input.categoryIds = [3, 7];
  input.mainCategoryId = 7;
  expect(appSectionStatus(input, noMedia).categories).toBe(true);
  input.mainCategoryId = 9;
  expect(appSectionStatus(input, noMedia).categories).toBe(false);
  input.mainCategoryId = 3;
  input.categoryIds = [3, 7, 8, 9];
  expect(appSectionStatus(input, noMedia).categories).toBe(false);
});

test("media needs both an icon and a screenshot", () => {
  const input = emptyAppListingInput();
  expect(appSectionStatus(input, { hasIcon: true, screenshotCount: 0 }).media).toBe(false);
  expect(appSectionStatus(input, { hasIcon: false, screenshotCount: 2 }).media).toBe(false);
  expect(appSectionStatus(input, { hasIcon: true, screenshotCount: 1 }).media).toBe(true);
});

test("a complete draft finishes every required section", () => {
  const input = emptyAppListingInput();
  input.name = "Mernyx";
  input.tagline = "A calm notes app for HarmonyOS";
  input.developer = "Aurora Studio";
  input.description = "x".repeat(100);
  input.website = "https://mernyx.com";
  input.pricing = "freemium";
  input.categoryIds = [5];
  input.mainCategoryId = 5;
  const status = appSectionStatus(input, { hasIcon: true, screenshotCount: 6 });
  expect(completedRequiredCount(status)).toBe(6);
});

test("the slug mirrors the server derivation", () => {
  expect(appSlug("Mernyx")).toBe("mernyx");
  expect(appSlug("  Draw.io 2 ")).toBe("draw-io-2");
  expect(appSlug("!!!")).toBe("app");
});

test("the deal is active through its end date", () => {
  const now = new Date("2026-06-15T12:00:00Z");
  const base = { discountOffer: "20% off", discountCode: "HARMONY20", discountEndsOn: "" };
  expect(discountActiveNow(base, now)).toBe(true);
  expect(discountActiveNow({ ...base, discountEndsOn: "2026-06-15" }, now)).toBe(true);
  expect(discountActiveNow({ ...base, discountEndsOn: "2026-06-14" }, now)).toBe(false);
  expect(discountActiveNow({ ...base, discountCode: "" }, now)).toBe(false);
});

test("a stored listing converts back to a form document", () => {
  const listing = {
    id: 4,
    slug: "aurora-notes",
    name: "Aurora Notes",
    tagline: "",
    description: "",
    developer: "Aurora Studio",
    status: "published",
    hasIcon: true,
    iconWidth: 1024,
    iconHeight: 1024,
    videoUrl: "",
    website: "https://aurora.example.com",
    appgalleryUrl: "",
    pricing: "freemium",
    languages: ["English"],
    devices: ["phone", "tablet"],
    isOpenSource: false,
    githubUrl: "",
    worksOffline: true,
    discountOffer: "",
    discountCode: "",
    discountEndsOn: "",
    discountActive: false,
    badgeEnabled: true,
    badgeTheme: "dark",
    categories: [
      { id: 9, slug: "design-graphics", name: "Design & Graphics", icon: "pen-tool", isMain: true, position: 1 },
      { id: 13, slug: "productivity", name: "Productivity", icon: "zap", isMain: false, position: 2 },
    ],
    alternatives: [{ id: 2, slug: "drawio", name: "draw.io", position: 1 }],
    socialLinks: [{ platform: "x", value: "@aurora", position: 1 }],
    screenshots: [],
    sections: {
      about: true,
      media: true,
      distribution: true,
      pricing: true,
      categories: true,
      alternatives: true,
      social: true,
      deal: true,
      badge: true,
    },
    canPublish: true,
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  } satisfies AppListing;
  const input = toAppListingInput(listing);
  expect(input.categoryIds).toEqual([9, 13]);
  expect(input.mainCategoryId).toBe(9);
  expect(input.alternativeIds).toEqual([2]);
  expect(input.socialLinks).toEqual([{ platform: "x", value: "@aurora" }]);
  expect(input.badgeTheme).toBe("dark");
});
