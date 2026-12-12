package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func mustAppCategory(t *testing.T, s *Store, slug string) model.AppCategory {
	t.Helper()
	categories, err := s.ListAppCategories(context.Background())
	if err != nil {
		t.Fatalf("ListAppCategories: %v", err)
	}
	for _, category := range categories {
		if category.Slug == slug {
			return category
		}
	}
	t.Fatalf("seeded category %q not found in %v", slug, categories)
	return model.AppCategory{}
}

func TestAppListingRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	other, err := s.CreateAppListing(ctx, model.AppListing{
		Slug: "drawio", Name: "draw.io", Status: model.AppStatusPublished, BadgeEnabled: true, BadgeTheme: model.BadgeThemeAuto,
	})
	if err != nil {
		t.Fatalf("CreateAppListing(other): %v", err)
	}

	design := mustAppCategory(t, s, "design-graphics")
	productivity := mustAppCategory(t, s, "productivity")
	ends := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	created, err := s.CreateAppListing(ctx, model.AppListing{
		Slug: "aurora-notes", Name: "Aurora Notes", Tagline: "A calm notes app for HarmonyOS",
		Description: strings.Repeat("A diagram editor. ", 10), Developer: "Aurora Studio",
		Website: "https://harmony.example.com",
		Pricing: model.PricingFreemium, Devices: []string{"phone", "tablet"},
		Languages: []string{"English", "Chinese"}, WorksOffline: true,
		DiscountOffer: "20% off", DiscountCode: "HARMONY20", DiscountEndsOn: &ends,
		BadgeEnabled: true, BadgeTheme: model.BadgeThemeAuto,
		Categories: []model.AppCategoryAssignment{
			{Category: design, IsMain: true},
			{Category: productivity},
		},
		Alternatives: []model.AppAlternative{{ID: other.ID, Slug: other.Slug, Name: other.Name}},
		SocialLinks:  []model.AppSocialLink{{Platform: "x", Value: "@aurora"}, {Platform: "github", Value: "https://github.com/aurora/aurora-notes"}},
	})
	if err != nil {
		t.Fatalf("CreateAppListing: %v", err)
	}

	got, err := s.GetAppListing(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetAppListing: %v", err)
	}
	if got.Slug != "aurora-notes" || got.Status != model.AppStatusDraft {
		t.Errorf("unexpected listing identity: %+v", got)
	}
	if len(got.Languages) != 2 || got.Languages[1] != "Chinese" {
		t.Errorf("languages round trip failed: %v", got.Languages)
	}
	if main, ok := got.MainCategory(); !ok || main.Category.Slug != "design-graphics" {
		t.Errorf("main category = %+v, %v", main, ok)
	}
	if len(got.Categories) != 2 || got.Categories[1].Category.Slug != "productivity" {
		t.Errorf("categories round trip failed: %+v", got.Categories)
	}
	if len(got.Alternatives) != 1 || got.Alternatives[0].ID != other.ID {
		t.Errorf("alternatives round trip failed: %+v", got.Alternatives)
	}
	if len(got.SocialLinks) != 2 || got.SocialLinks[0].Platform != "x" {
		t.Errorf("social links round trip failed: %+v", got.SocialLinks)
	}
	if got.DiscountEndsOn == nil || !got.DiscountEndsOn.Equal(ends) {
		t.Errorf("discount end = %v, want %v", got.DiscountEndsOn, ends)
	}

	bySlug, err := s.GetAppListingBySlug(ctx, "aurora-notes")
	if err != nil || bySlug.ID != created.ID {
		t.Errorf("GetAppListingBySlug = %+v, %v", bySlug, err)
	}

	// The icon is stored separately and list views report it without bytes.
	if err := s.UpdateAppIcon(ctx, created.ID, []byte{1, 2, 3}, "image/png", 512, 512); err != nil {
		t.Fatalf("UpdateAppIcon: %v", err)
	}
	listed, err := s.ListAppListings(ctx)
	if err != nil {
		t.Fatalf("ListAppListings: %v", err)
	}
	found := false
	for _, app := range listed {
		if app.ID != created.ID {
			continue
		}
		found = true
		if !app.HasIcon || len(app.Icon) != 0 {
			t.Errorf("listed icon = has %v, %d bytes; want flag only", app.HasIcon, len(app.Icon))
		}
	}
	if !found {
		t.Error("created listing missing from list")
	}

	// Screenshots append, compact on delete and reorder by id list.
	first, err := s.AddAppScreenshot(ctx, created.ID, []byte("one"), "image/png", 1080, 2340)
	if err != nil {
		t.Fatalf("AddAppScreenshot(first): %v", err)
	}
	second, err := s.AddAppScreenshot(ctx, created.ID, []byte("two"), "image/png", 1080, 2340)
	if err != nil {
		t.Fatalf("AddAppScreenshot(second): %v", err)
	}
	if first.Position != 1 || second.Position != 2 {
		t.Errorf("positions = %d, %d; want 1, 2", first.Position, second.Position)
	}
	if err := s.ReorderAppScreenshots(ctx, created.ID, []int64{second.ID, first.ID}); err != nil {
		t.Fatalf("ReorderAppScreenshots: %v", err)
	}
	if err := s.DeleteAppScreenshot(ctx, created.ID, second.ID); err != nil {
		t.Fatalf("DeleteAppScreenshot: %v", err)
	}
	got, err = s.GetAppListing(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetAppListing after screenshot ops: %v", err)
	}
	if len(got.Screenshots) != 1 || got.Screenshots[0].ID != first.ID || got.Screenshots[0].Position != 1 {
		t.Errorf("screenshots after ops = %+v", got.Screenshots)
	}
	if _, _, err := s.GetAppScreenshot(ctx, created.ID, second.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted screenshot still readable: %v", err)
	}

	// Update replaces relations wholesale; the icon survives an update.
	got.Categories = []model.AppCategoryAssignment{{Category: productivity, IsMain: true}}
	got.SocialLinks = nil
	if _, err := s.UpdateAppListing(ctx, got); err != nil {
		t.Fatalf("UpdateAppListing: %v", err)
	}
	updated, err := s.GetAppListing(ctx, got.ID)
	if err != nil {
		t.Fatalf("GetAppListing after update: %v", err)
	}
	if len(updated.Categories) != 1 || !updated.Categories[0].IsMain || len(updated.SocialLinks) != 0 {
		t.Errorf("relations after update = %+v / %+v", updated.Categories, updated.SocialLinks)
	}
	if !updated.HasIcon || len(updated.Icon) != 3 {
		t.Errorf("icon after update = %v, %d bytes", updated.HasIcon, len(updated.Icon))
	}

	if err := s.DeleteAppListing(ctx, created.ID); err != nil {
		t.Fatalf("DeleteAppListing: %v", err)
	}
	if _, err := s.GetAppListing(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted listing still readable: %v", err)
	}
}

func TestAppSectionCompleteness(t *testing.T) {
	app := model.AppListing{BadgeTheme: model.BadgeThemeAuto}
	for _, section := range model.RequiredAppSections {
		complete := app.SectionComplete(section)
		if section == model.SectionBadge && !complete {
			t.Error("badge section should be complete with the default theme")
		}
		if section != model.SectionBadge && complete {
			t.Errorf("empty listing must not complete %s", section)
		}
	}
	if app.CanPublish() {
		t.Error("empty listing must not be publishable")
	}
	// Optional sections never block.
	for _, section := range []model.AppListingSection{model.SectionAlternatives, model.SectionSocial, model.SectionDeal} {
		if !app.SectionComplete(section) {
			t.Errorf("optional section %s must always be complete", section)
		}
	}

	// The 80-character description rule counts runes, not bytes: 80 CJK
	// characters are 240 bytes but exactly at the limit.
	app.Name = "Aurora Notes"
	app.Tagline = "Editor"
	app.Developer = "Aurora Studio"
	app.Description = strings.Repeat("界", 79)
	if app.SectionComplete(model.SectionAbout) {
		t.Error("79-rune description must not complete about")
	}
	app.Description = strings.Repeat("界", 80)
	if !app.SectionComplete(model.SectionAbout) {
		t.Error("80-rune description should complete about")
	}

	app.HasIcon = true
	app.Screenshots = []model.AppScreenshot{{ID: 1}}
	app.Website = "https://aurora.example.com"
	app.Pricing = model.PricingFree
	app.Categories = []model.AppCategoryAssignment{{IsMain: true}}
	if missing := app.IncompleteRequiredSections(); len(missing) != 0 {
		t.Errorf("complete listing missing sections: %v", missing)
	}
	if !app.CanPublish() {
		t.Error("complete listing should be publishable")
	}

	// Two mains or four categories break the categories section even though
	// the store would never write them.
	app.Categories = []model.AppCategoryAssignment{{IsMain: true}, {IsMain: true}}
	if app.SectionComplete(model.SectionCategories) {
		t.Error("two main categories must not complete categories")
	}
	app.Categories = []model.AppCategoryAssignment{{IsMain: true}, {}, {}, {}}
	if app.SectionComplete(model.SectionCategories) {
		t.Error("four categories must not complete categories")
	}
}

func TestAppDiscountActive(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	app := model.AppListing{DiscountOffer: "20% off", DiscountCode: "HARMONY20"}
	if !app.DiscountActive(now) {
		t.Error("open-ended deal should be active")
	}
	endsToday := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	app.DiscountEndsOn = &endsToday
	if !app.DiscountActive(now) {
		t.Error("deal ending today should still be active")
	}
	endedYesterday := time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)
	app.DiscountEndsOn = &endedYesterday
	if app.DiscountActive(now) {
		t.Error("deal that ended yesterday must not be active")
	}
	app.DiscountEndsOn = nil
	app.DiscountCode = ""
	if app.DiscountActive(now) {
		t.Error("offer without code must not be active")
	}
}
