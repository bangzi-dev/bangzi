package model

import (
	"time"
	"unicode/utf8"
)

// AppStatus is the lifecycle of a listing. A draft is saved freely (the
// submission form autosaves), pending is submitted for review, and only a
// listing whose required sections are complete may become published.
type AppStatus string

// App listing statuses.
const (
	AppStatusDraft     AppStatus = "draft"
	AppStatusPending   AppStatus = "pending"
	AppStatusPublished AppStatus = "published"
	AppStatusRejected  AppStatus = "rejected"
	AppStatusArchived  AppStatus = "archived"
)

// PricingModel is how the app is paid for, as the form's segmented control
// offers it. Empty means the section has not been answered yet.
type PricingModel string

// Pricing models.
const (
	PricingFree         PricingModel = "free"
	PricingFreemium     PricingModel = "freemium"
	PricingOneTime      PricingModel = "one_time"
	PricingSubscription PricingModel = "subscription"
)

// HarmonyDevices is the closed set of device types a listing can declare.
// A listing may support several at once (a phone app that also runs on a
// tablet), so the form offers them as toggleable chips, not a single pick.
var HarmonyDevices = map[string]bool{
	"phone": true, "tablet": true, "pc": true,
	"wearable": true, "tv": true, "car": true,
}

// Badge themes for the embed badge.
const (
	BadgeThemeAuto  = "auto"
	BadgeThemeLight = "light"
	BadgeThemeDark  = "dark"
)

// AppSocialPlatforms is the closed set of platforms the form offers. The
// database CHECK carries the same list.
var AppSocialPlatforms = map[string]bool{
	"x": true, "bluesky": true, "threads": true, "mastodon": true,
	"discord": true, "youtube": true, "github": true,
}

// Submission form limits. The migration CHECKs mirror the caps; the
// description minimum is a publish rule, not a storage rule, because drafts
// are saved half-written.
const (
	AppNameMax            = 40
	AppTaglineMax         = 60
	AppDescriptionMax     = 4000
	AppDescriptionMin     = 80
	AppDeveloperMax       = 80
	AppDiscountMax        = 20
	AppMaxCategories      = 3
	AppMaxScreenshots     = 10
	AppMaxIconBytes       = 10 << 20
	AppMaxScreenshotBytes = 10 << 20
)

// AppListingSection identifies one section of the submission form. The left
// navigation of the form is these sections in order; required ones gate
// publishing.
type AppListingSection string

// Submission form sections, in form order.
const (
	SectionAbout        AppListingSection = "about"
	SectionMedia        AppListingSection = "media"
	SectionDistribution AppListingSection = "distribution"
	SectionPricing      AppListingSection = "pricing"
	SectionCategories   AppListingSection = "categories"
	SectionAlternatives AppListingSection = "alternatives"
	SectionSocial       AppListingSection = "social"
	SectionDeal         AppListingSection = "deal"
	SectionBadge        AppListingSection = "badge"
)

// RequiredAppSections are the sections that must be complete before a listing
// may be published, in form order.
var RequiredAppSections = []AppListingSection{
	SectionAbout, SectionMedia, SectionDistribution, SectionPricing, SectionCategories, SectionBadge,
}

// AppCategory is one catalogue category a listing can belong to.
type AppCategory struct {
	ID        int64
	Slug      string
	Name      string
	Icon      string
	SortOrder int
	Active    bool
}

// AppCategoryAssignment attaches a category to a listing. Exactly one
// assignment per listing is main.
type AppCategoryAssignment struct {
	Category AppCategory
	IsMain   bool
	Position int
}

// AppAlternative is another listing this one is an alternative to.
type AppAlternative struct {
	ID       int64
	Slug     string
	Name     string
	Position int
}

// AppSocialLink is one filled-in social field. Value is kept as typed
// (a handle or a URL, per platform); link building is a view concern.
type AppSocialLink struct {
	Platform string
	Value    string
	Position int
}

// AppScreenshot is the metadata of one screenshot. The bytes are loaded on
// demand through the store so list and edit views never carry up to 10 MiB
// per image.
type AppScreenshot struct {
	ID        int64
	AppID     int64
	Position  int
	MIME      string
	Width     int
	Height    int
	SizeBytes int64
	CreatedAt time.Time
}

// AppListing is one directory entry and everything the submission form edits
// around it. Icon carries the bytes on a full load; HasIcon is set even when
// they are not (list views).
type AppListing struct {
	ID          int64
	Slug        string
	Name        string
	Tagline     string
	Description string
	Developer   string
	SubmittedBy *int64
	Status      AppStatus

	Icon       []byte
	IconMIME   string
	IconWidth  int
	IconHeight int
	HasIcon    bool

	VideoURL string

	Website       string
	AppGalleryURL string

	Pricing PricingModel
	// Languages are the languages the app itself ships in (menus, settings,
	// help), stored as a JSON list like monitor tags. Devices is the same
	// shape: the HarmonyOS device types the app declares support for.
	Languages    []string
	Devices      []string
	IsOpenSource bool
	GitHubURL    string
	WorksOffline bool

	DiscountOffer  string
	DiscountCode   string
	DiscountEndsOn *time.Time

	BadgeEnabled bool
	BadgeTheme   string

	SubmittedAt *time.Time
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time

	Screenshots  []AppScreenshot
	Categories   []AppCategoryAssignment
	Alternatives []AppAlternative
	SocialLinks  []AppSocialLink
}

// MainCategory returns the listing's main category assignment, if any.
func (a AppListing) MainCategory() (AppCategoryAssignment, bool) {
	for _, assignment := range a.Categories {
		if assignment.IsMain {
			return assignment, true
		}
	}
	return AppCategoryAssignment{}, false
}

// DiscountActive reports whether the member deal should show: an offer with
// a code, not past its end date. The end date is a calendar day, so the deal
// runs through that whole day.
func (a AppListing) DiscountActive(now time.Time) bool {
	if a.DiscountOffer == "" || a.DiscountCode == "" {
		return false
	}
	if a.DiscountEndsOn == nil {
		return true
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(a.DiscountEndsOn.UTC().Year(), a.DiscountEndsOn.UTC().Month(), a.DiscountEndsOn.UTC().Day(), 0, 0, 0, 0, time.UTC)
	return !today.After(end)
}

// SectionComplete reports whether one form section is satisfied. Optional
// sections (alternatives, social, deal) are always complete: they never
// block publishing, they only add to the page.
func (a AppListing) SectionComplete(section AppListingSection) bool {
	switch section {
	case SectionAbout:
		return a.Name != "" && a.Tagline != "" && a.Developer != "" &&
			utf8.RuneCountInString(a.Description) >= AppDescriptionMin
	case SectionMedia:
		return (a.HasIcon || len(a.Icon) > 0) && len(a.Screenshots) >= 1
	case SectionDistribution:
		return a.Website != ""
	case SectionPricing:
		return a.Pricing != ""
	case SectionCategories:
		if len(a.Categories) == 0 || len(a.Categories) > AppMaxCategories {
			return false
		}
		mains := 0
		for _, assignment := range a.Categories {
			if assignment.IsMain {
				mains++
			}
		}
		return mains == 1
	case SectionBadge:
		return a.BadgeTheme == BadgeThemeAuto || a.BadgeTheme == BadgeThemeLight || a.BadgeTheme == BadgeThemeDark
	default:
		return true
	}
}

// IncompleteRequiredSections lists the required sections that are not yet
// complete, in form order. Publish is refused while this is non-empty.
func (a AppListing) IncompleteRequiredSections() []AppListingSection {
	var out []AppListingSection
	for _, section := range RequiredAppSections {
		if !a.SectionComplete(section) {
			out = append(out, section)
		}
	}
	return out
}

// CanPublish reports whether every required section is complete.
func (a AppListing) CanPublish() bool { return len(a.IncompleteRequiredSections()) == 0 }
