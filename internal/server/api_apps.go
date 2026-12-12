package server

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// App listing media limits, from the form's own hints: a square icon of at
// least 512 px. Screenshot dimensions are not policed; only the
// per-file size and the count cap (model.AppMaxScreenshots) apply.
const (
	maxAppIconBytes       = model.AppMaxIconBytes
	maxAppScreenshotBytes = model.AppMaxScreenshotBytes
	minAppIconSide        = 512
)

var discountPattern = regexp.MustCompile(`^[A-Z0-9-]+$`)

type appSocialLinkInput struct {
	Platform string `json:"platform"`
	Value    string `json:"value"`
}

// appListingInput is the writable part of a listing: exactly what the
// submission form saves. Media (icon, screenshots) and identity (slug,
// status) are not form fields and have their own routes.
type appListingInput struct {
	Name           string               `json:"name"`
	Tagline        string               `json:"tagline"`
	Description    string               `json:"description"`
	Developer      string               `json:"developer"`
	VideoURL       string               `json:"videoUrl"`
	Website        string               `json:"website"`
	AppGalleryURL  string               `json:"appgalleryUrl"`
	Pricing        string               `json:"pricing"`
	Languages      []string             `json:"languages"`
	Devices        []string             `json:"devices"`
	IsOpenSource   bool                 `json:"isOpenSource"`
	GitHubURL      string               `json:"githubUrl"`
	WorksOffline   bool                 `json:"worksOffline"`
	DiscountOffer  string               `json:"discountOffer"`
	DiscountCode   string               `json:"discountCode"`
	DiscountEndsOn string               `json:"discountEndsOn"`
	BadgeEnabled   bool                 `json:"badgeEnabled"`
	BadgeTheme     string               `json:"badgeTheme"`
	CategoryIDs    []int64              `json:"categoryIds"`
	MainCategoryID int64                `json:"mainCategoryId"`
	AlternativeIDs []int64              `json:"alternativeIds"`
	SocialLinks    []appSocialLinkInput `json:"socialLinks"`
}

type appCategoryView struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	IsMain   bool   `json:"isMain"`
	Position int    `json:"position"`
}

type appAlternativeView struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Position int    `json:"position"`
}

type appSocialLinkView struct {
	Platform string `json:"platform"`
	Value    string `json:"value"`
	Position int    `json:"position"`
}

type appScreenshotView struct {
	ID        int64  `json:"id"`
	Position  int    `json:"position"`
	MIME      string `json:"mime"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	SizeBytes int64  `json:"sizeBytes"`
	URL       string `json:"url"`
}

type appCategoryCatalogView struct {
	ID        int64  `json:"id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	SortOrder int    `json:"sortOrder"`
}

type appListingView struct {
	ID             int64                `json:"id"`
	Slug           string               `json:"slug"`
	Name           string               `json:"name"`
	Tagline        string               `json:"tagline"`
	Description    string               `json:"description"`
	Developer      string               `json:"developer"`
	Status         string               `json:"status"`
	HasIcon        bool                 `json:"hasIcon"`
	IconURL        string               `json:"iconUrl,omitempty"`
	IconWidth      int                  `json:"iconWidth"`
	IconHeight     int                  `json:"iconHeight"`
	VideoURL       string               `json:"videoUrl"`
	Website        string               `json:"website"`
	AppGalleryURL  string               `json:"appgalleryUrl"`
	Pricing        string               `json:"pricing"`
	Languages      []string             `json:"languages"`
	Devices        []string             `json:"devices"`
	IsOpenSource   bool                 `json:"isOpenSource"`
	GitHubURL      string               `json:"githubUrl"`
	WorksOffline   bool                 `json:"worksOffline"`
	DiscountOffer  string               `json:"discountOffer"`
	DiscountCode   string               `json:"discountCode"`
	DiscountEndsOn string               `json:"discountEndsOn"`
	DiscountActive bool                 `json:"discountActive"`
	BadgeEnabled   bool                 `json:"badgeEnabled"`
	BadgeTheme     string               `json:"badgeTheme"`
	Categories     []appCategoryView    `json:"categories"`
	Alternatives   []appAlternativeView `json:"alternatives"`
	SocialLinks    []appSocialLinkView  `json:"socialLinks"`
	Screenshots    []appScreenshotView  `json:"screenshots"`
	Sections       map[string]bool      `json:"sections"`
	CanPublish     bool                 `json:"canPublish"`
	SubmittedAt    *time.Time           `json:"submittedAt,omitempty"`
	PublishedAt    *time.Time           `json:"publishedAt,omitempty"`
	CreatedAt      time.Time            `json:"createdAt"`
	UpdatedAt      time.Time            `json:"updatedAt"`
}

var allAppSections = []model.AppListingSection{
	model.SectionAbout, model.SectionMedia, model.SectionDistribution,
	model.SectionPricing, model.SectionCategories, model.SectionAlternatives,
	model.SectionSocial, model.SectionDeal, model.SectionBadge,
}

func toAppListingView(app model.AppListing) appListingView {
	view := appListingView{
		ID:             app.ID,
		Slug:           app.Slug,
		Name:           app.Name,
		Tagline:        app.Tagline,
		Description:    app.Description,
		Developer:      app.Developer,
		Status:         string(app.Status),
		HasIcon:        app.HasIcon || len(app.Icon) > 0,
		IconWidth:      app.IconWidth,
		IconHeight:     app.IconHeight,
		VideoURL:       app.VideoURL,
		Website:        app.Website,
		AppGalleryURL:  app.AppGalleryURL,
		Pricing:        string(app.Pricing),
		Languages:      app.Languages,
		Devices:        app.Devices,
		IsOpenSource:   app.IsOpenSource,
		GitHubURL:      app.GitHubURL,
		WorksOffline:   app.WorksOffline,
		DiscountOffer:  app.DiscountOffer,
		DiscountCode:   app.DiscountCode,
		DiscountActive: app.DiscountActive(time.Now()),
		BadgeEnabled:   app.BadgeEnabled,
		BadgeTheme:     app.BadgeTheme,
		CanPublish:     app.CanPublish(),
		SubmittedAt:    app.SubmittedAt,
		PublishedAt:    app.PublishedAt,
		CreatedAt:      app.CreatedAt,
		UpdatedAt:      app.UpdatedAt,
		Sections:       make(map[string]bool, len(allAppSections)),
	}
	if view.HasIcon {
		view.IconURL = fmt.Sprintf("/api/v1/apps/%d/icon", app.ID)
	}
	if app.DiscountEndsOn != nil {
		view.DiscountEndsOn = app.DiscountEndsOn.Format("2006-01-02")
	}
	if view.Languages == nil {
		view.Languages = []string{}
	}
	if view.Devices == nil {
		view.Devices = []string{}
	}
	for _, section := range allAppSections {
		view.Sections[string(section)] = app.SectionComplete(section)
	}
	for _, assignment := range app.Categories {
		view.Categories = append(view.Categories, appCategoryView{
			ID: assignment.Category.ID, Slug: assignment.Category.Slug,
			Name: assignment.Category.Name, Icon: assignment.Category.Icon,
			IsMain: assignment.IsMain, Position: assignment.Position,
		})
	}
	for _, alternative := range app.Alternatives {
		view.Alternatives = append(view.Alternatives, appAlternativeView{
			ID: alternative.ID, Slug: alternative.Slug, Name: alternative.Name, Position: alternative.Position,
		})
	}
	for _, link := range app.SocialLinks {
		view.SocialLinks = append(view.SocialLinks, appSocialLinkView{
			Platform: link.Platform, Value: link.Value, Position: link.Position,
		})
	}
	for _, shot := range app.Screenshots {
		view.Screenshots = append(view.Screenshots, appScreenshotView{
			ID: shot.ID, Position: shot.Position, MIME: shot.MIME,
			Width: shot.Width, Height: shot.Height, SizeBytes: shot.SizeBytes,
			URL: fmt.Sprintf("/api/v1/apps/%d/screenshots/%d", app.ID, shot.ID),
		})
	}
	if view.Categories == nil {
		view.Categories = []appCategoryView{}
	}
	if view.Alternatives == nil {
		view.Alternatives = []appAlternativeView{}
	}
	if view.SocialLinks == nil {
		view.SocialLinks = []appSocialLinkView{}
	}
	if view.Screenshots == nil {
		view.Screenshots = []appScreenshotView{}
	}
	return view
}

func (s *Server) handleListAppListings(w http.ResponseWriter, r *http.Request) {
	apps, err := s.deps.Store.ListAppListings(r.Context())
	if err != nil {
		writeStoreError(w, err, "app listings")
		return
	}
	out := make([]appListingView, 0, len(apps))
	for _, app := range apps {
		out = append(out, toAppListingView(app))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSearchAppListings(w http.ResponseWriter, r *http.Request) {
	found, err := s.deps.Store.SearchAppListings(r.Context(), int64(queryInt(r, "excludeId", 0)), queryString(r, "q", ""))
	if err != nil {
		writeStoreError(w, err, "app listings")
		return
	}
	out := make([]appAlternativeView, 0, len(found))
	for _, app := range found {
		out = append(out, appAlternativeView{ID: app.ID, Slug: app.Slug, Name: app.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListAppCategories(w http.ResponseWriter, r *http.Request) {
	categories, err := s.deps.Store.ListAppCategories(r.Context())
	if err != nil {
		writeStoreError(w, err, "app categories")
		return
	}
	out := make([]appCategoryCatalogView, 0, len(categories))
	for _, category := range categories {
		out = append(out, appCategoryCatalogView{
			ID: category.ID, Slug: category.Slug, Name: category.Name, Icon: category.Icon, SortOrder: category.SortOrder,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetAppListing(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app, err := s.deps.Store.GetAppListing(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	writeJSON(w, http.StatusOK, toAppListingView(app))
}

func (s *Server) handleCreateAppListing(w http.ResponseWriter, r *http.Request) {
	var body appListingInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app, err := s.appFromInput(r.Context(), body, model.AppListing{ID: 0, BadgeEnabled: true, BadgeTheme: model.BadgeThemeAuto})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app.Slug, err = s.uniqueAppSlug(r.Context(), app.Name)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	if userID := s.currentUserID(r.Context()); userID != 0 {
		app.SubmittedBy = &userID
	}
	created, err := s.deps.Store.CreateAppListing(r.Context(), app)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	writeJSON(w, http.StatusCreated, toAppListingView(created))
}

func (s *Server) handleUpdateAppListing(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.deps.Store.GetAppListing(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	var body appListingInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app, err := s.appFromInput(r.Context(), body, existing)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.deps.Store.UpdateAppListing(r.Context(), app)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	writeJSON(w, http.StatusOK, toAppListingView(updated))
}

func (s *Server) handleDeleteAppListing(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetAppListing(r.Context(), id); err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	if err := s.deps.Store.DeleteAppListing(r.Context(), id); err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePublishAppListing and handleSubmitAppListing are the two lifecycle
// doors: submit puts a complete listing in front of a reviewer (pending),
// publish makes it live. Both refuse an incomplete listing, so a published
// page can never be missing a required section.
func (s *Server) handlePublishAppListing(w http.ResponseWriter, r *http.Request) {
	s.transitionAppListing(w, r, model.AppStatusPublished)
}

func (s *Server) handleSubmitAppListing(w http.ResponseWriter, r *http.Request) {
	s.transitionAppListing(w, r, model.AppStatusPending)
}

func (s *Server) transitionAppListing(w http.ResponseWriter, r *http.Request, target model.AppStatus) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app, err := s.deps.Store.GetAppListing(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	if missing := app.IncompleteRequiredSections(); len(missing) > 0 {
		names := make([]string, 0, len(missing))
		for _, section := range missing {
			names = append(names, string(section))
		}
		writeError(w, http.StatusUnprocessableEntity, "complete these sections first: "+strings.Join(names, ", "))
		return
	}
	now := time.Now().UTC()
	submittedAt := app.SubmittedAt
	if submittedAt == nil {
		submittedAt = &now
	}
	publishedAt := app.PublishedAt
	if target == model.AppStatusPublished {
		publishedAt = &now
	}
	if err := s.deps.Store.SetAppListingStatus(r.Context(), id, target, submittedAt, publishedAt); err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	updated, err := s.deps.Store.GetAppListing(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	writeJSON(w, http.StatusOK, toAppListingView(updated))
}

func (s *Server) handleGetAppIcon(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app, err := s.deps.Store.GetAppListing(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	if len(app.Icon) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", app.IconMIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", iconCSP)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(app.Icon); err != nil {
		s.deps.Logger.Error("write app icon", "error", err)
	}
}

func (s *Server) handleUploadAppIcon(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetAppListing(r.Context(), id); err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	payload, status, message := readUpload(w, r, "icon", maxAppIconBytes)
	if message != "" {
		writeError(w, status, message)
		return
	}
	// PNG only, square, at least 512x512: the form's own spec, enforced on
	// the decoded dimensions rather than the file name.
	config, err := png.DecodeConfig(bytes.NewReader(payload))
	if err != nil {
		writeError(w, http.StatusBadRequest, "the icon must be a PNG image")
		return
	}
	if config.Width != config.Height {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("the icon must be square, got %dx%d", config.Width, config.Height))
		return
	}
	if config.Width < minAppIconSide {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("the icon must be at least %d x %d, got %dx%d", minAppIconSide, minAppIconSide, config.Width, config.Height))
		return
	}
	if err := s.deps.Store.UpdateAppIcon(r.Context(), id, payload, "image/png", config.Width, config.Height); err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	s.writeAppListing(w, r, id)
}

func (s *Server) handleDeleteAppIcon(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetAppListing(r.Context(), id); err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	if err := s.deps.Store.UpdateAppIcon(r.Context(), id, nil, "", 0, 0); err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetAppScreenshot(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	screenshotID, err := pathIDValue(r, "screenshotId")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	shot, data, err := s.deps.Store.GetAppScreenshot(r.Context(), id, screenshotID)
	if err != nil {
		writeStoreError(w, err, "app screenshot")
		return
	}
	w.Header().Set("Content-Type", shot.MIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", iconCSP)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(data); err != nil {
		s.deps.Logger.Error("write app screenshot", "error", err)
	}
}

func (s *Server) handleUploadAppScreenshot(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.deps.Store.GetAppListing(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	if len(existing.Screenshots) >= model.AppMaxScreenshots {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("an app listing holds at most %d screenshots", model.AppMaxScreenshots))
		return
	}
	payload, status, message := readUpload(w, r, "screenshot", maxAppScreenshotBytes)
	if message != "" {
		writeError(w, status, message)
		return
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(payload))
	if err != nil || (format != "png" && format != "jpeg") {
		writeError(w, http.StatusBadRequest, "a screenshot must be a PNG or JPEG image")
		return
	}
	mime := "image/" + format
	if format == "jpeg" {
		mime = "image/jpeg"
	}
	if _, err := s.deps.Store.AddAppScreenshot(r.Context(), id, payload, mime, config.Width, config.Height); err != nil {
		writeStoreError(w, err, "app screenshot")
		return
	}
	s.writeAppListing(w, r, id)
}

func (s *Server) handleDeleteAppScreenshot(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	screenshotID, err := pathIDValue(r, "screenshotId")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, _, err := s.deps.Store.GetAppScreenshot(r.Context(), id, screenshotID); err != nil {
		writeStoreError(w, err, "app screenshot")
		return
	}
	if err := s.deps.Store.DeleteAppScreenshot(r.Context(), id, screenshotID); err != nil {
		writeStoreError(w, err, "app screenshot")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type appScreenshotOrderInput struct {
	IDs []int64 `json:"ids"`
}

func (s *Server) handleReorderAppScreenshots(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body appScreenshotOrderInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.deps.Store.ReorderAppScreenshots(r.Context(), id, body.IDs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeAppListing(w, r, id)
}

func (s *Server) writeAppListing(w http.ResponseWriter, r *http.Request, id int64) {
	app, err := s.deps.Store.GetAppListing(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "app listing")
		return
	}
	writeJSON(w, http.StatusOK, toAppListingView(app))
}

// readUpload reads one multipart file field under a byte cap. It returns
// the payload, or the HTTP status and message to answer with.
func readUpload(w http.ResponseWriter, r *http.Request, field string, maxBytes int) ([]byte, int, string) {
	r.Body = http.MaxBytesReader(w, r.Body, int64(maxBytes)+1024)
	file, _, err := r.FormFile(field)
	if err != nil {
		return nil, http.StatusBadRequest, "a " + field + " file is required"
	}
	defer file.Close()

	payload := make([]byte, 0, 64<<10)
	buffer := make([]byte, 32<<10)
	for {
		n, readErr := file.Read(buffer)
		payload = append(payload, buffer[:n]...)
		if len(payload) > maxBytes {
			return nil, http.StatusRequestEntityTooLarge, fmt.Sprintf("the %s must be %d MiB or smaller", field, maxBytes>>20)
		}
		if readErr != nil {
			break
		}
	}
	return payload, 0, ""
}

// appFromInput validates a form document and turns it into a listing.
// existing carries the slug, status and media forward untouched.
func (s *Server) appFromInput(ctx context.Context, in appListingInput, existing model.AppListing) (model.AppListing, error) {
	app := existing
	app.Name = strings.TrimSpace(in.Name)
	app.Tagline = strings.TrimSpace(in.Tagline)
	app.Description = strings.TrimSpace(in.Description)
	app.Developer = strings.TrimSpace(in.Developer)
	app.VideoURL = strings.TrimSpace(in.VideoURL)
	app.Website = strings.TrimSpace(in.Website)
	app.AppGalleryURL = strings.TrimSpace(in.AppGalleryURL)
	app.Pricing = model.PricingModel(strings.TrimSpace(in.Pricing))
	app.IsOpenSource = in.IsOpenSource
	app.GitHubURL = strings.TrimSpace(in.GitHubURL)
	app.WorksOffline = in.WorksOffline
	app.DiscountOffer = strings.TrimSpace(in.DiscountOffer)
	app.DiscountCode = strings.ToUpper(strings.TrimSpace(in.DiscountCode))
	app.BadgeEnabled = in.BadgeEnabled
	app.BadgeTheme = strings.TrimSpace(in.BadgeTheme)
	if app.BadgeTheme == "" {
		app.BadgeTheme = model.BadgeThemeAuto
	}

	switch {
	case utf8.RuneCountInString(app.Name) > model.AppNameMax:
		return model.AppListing{}, fmt.Errorf("name must be %d characters or fewer", model.AppNameMax)
	case utf8.RuneCountInString(app.Tagline) > model.AppTaglineMax:
		return model.AppListing{}, fmt.Errorf("tagline must be %d characters or fewer", model.AppTaglineMax)
	case utf8.RuneCountInString(app.Description) > model.AppDescriptionMax:
		return model.AppListing{}, fmt.Errorf("description must be %d characters or fewer", model.AppDescriptionMax)
	case utf8.RuneCountInString(app.Developer) > model.AppDeveloperMax:
		return model.AppListing{}, fmt.Errorf("developer must be %d characters or fewer", model.AppDeveloperMax)
	case utf8.RuneCountInString(app.DiscountOffer) > model.AppDiscountMax:
		return model.AppListing{}, fmt.Errorf("discountOffer must be %d characters or fewer", model.AppDiscountMax)
	}

	for field, value := range map[string]string{
		"website": app.Website, "appgalleryUrl": app.AppGalleryURL} {
		if value != "" && !validHTTPURL(value) {
			return model.AppListing{}, fmt.Errorf("%s must be an http or https URL", field)
		}
	}
	if app.VideoURL != "" && !validVideoURL(app.VideoURL) {
		return model.AppListing{}, fmt.Errorf("videoUrl must be a YouTube or Vimeo link, or an MP4 URL")
	}
	if app.GitHubURL != "" && !validGitHubURL(app.GitHubURL) {
		return model.AppListing{}, fmt.Errorf("githubUrl must be an https://github.com URL")
	}

	switch app.Pricing {
	case "", model.PricingFree, model.PricingFreemium, model.PricingOneTime, model.PricingSubscription:
	default:
		return model.AppListing{}, fmt.Errorf("pricing must be free, freemium, one_time or subscription")
	}
	switch app.BadgeTheme {
	case model.BadgeThemeAuto, model.BadgeThemeLight, model.BadgeThemeDark:
	default:
		return model.AppListing{}, fmt.Errorf("badgeTheme must be auto, light or dark")
	}

	// Languages: trimmed, de-duplicated (case-insensitively), capped.
	languages := make([]string, 0, len(in.Languages))
	seenLanguages := make(map[string]bool)
	for _, raw := range in.Languages {
		language := strings.TrimSpace(raw)
		if language == "" {
			continue
		}
		if utf8.RuneCountInString(language) > 35 {
			return model.AppListing{}, fmt.Errorf("a language name must be 35 characters or fewer")
		}
		key := strings.ToLower(language)
		if seenLanguages[key] {
			continue
		}
		seenLanguages[key] = true
		languages = append(languages, language)
	}
	if len(languages) > 20 {
		return model.AppListing{}, fmt.Errorf("at most 20 languages")
	}
	app.Languages = languages

	// Devices: from the closed HarmonyOS device set, de-duplicated.
	devices := make([]string, 0, len(in.Devices))
	seenDevices := make(map[string]bool)
	for _, raw := range in.Devices {
		device := strings.ToLower(strings.TrimSpace(raw))
		if device == "" {
			continue
		}
		if !model.HarmonyDevices[device] {
			return model.AppListing{}, fmt.Errorf("unknown device type %q", raw)
		}
		if seenDevices[device] {
			continue
		}
		seenDevices[device] = true
		devices = append(devices, device)
	}
	app.Devices = devices

	// The deal is a pair: an offer without a code (or the reverse) cannot
	// be redeemed, and an end date without an offer means nothing.
	switch {
	case (app.DiscountOffer == "") != (app.DiscountCode == ""):
		return model.AppListing{}, fmt.Errorf("discountOffer and discountCode must be given together")
	case app.DiscountCode != "" && !discountPattern.MatchString(app.DiscountCode):
		return model.AppListing{}, fmt.Errorf("discountCode may only contain letters, digits and hyphens")
	case utf8.RuneCountInString(app.DiscountCode) > 32:
		return model.AppListing{}, fmt.Errorf("discountCode must be 32 characters or fewer")
	}
	app.DiscountEndsOn = nil
	if ends := strings.TrimSpace(in.DiscountEndsOn); ends != "" {
		if app.DiscountOffer == "" {
			return model.AppListing{}, fmt.Errorf("discountEndsOn needs a discountOffer")
		}
		parsed, err := time.Parse("2006-01-02", ends)
		if err != nil {
			return model.AppListing{}, fmt.Errorf("discountEndsOn must be a date like 2026-12-31")
		}
		app.DiscountEndsOn = &parsed
	}

	// Categories: at most three, each must exist, exactly one main (the form
	// sends mainCategoryId; the first category is main when it is omitted).
	if len(in.CategoryIDs) > model.AppMaxCategories {
		return model.AppListing{}, fmt.Errorf("at most %d categories", model.AppMaxCategories)
	}
	categories := make([]model.AppCategoryAssignment, 0, len(in.CategoryIDs))
	seenCategories := make(map[int64]bool)
	for _, categoryID := range in.CategoryIDs {
		if seenCategories[categoryID] {
			continue
		}
		seenCategories[categoryID] = true
		category, err := s.deps.Store.GetAppCategory(ctx, categoryID)
		if err != nil {
			if err == store.ErrNotFound {
				return model.AppListing{}, fmt.Errorf("unknown category %d", categoryID)
			}
			return model.AppListing{}, fmt.Errorf("validate category %d: %w", categoryID, err)
		}
		categories = append(categories, model.AppCategoryAssignment{Category: category})
	}
	if len(categories) > 0 {
		mainID := in.MainCategoryID
		if mainID == 0 {
			mainID = categories[0].Category.ID
		}
		found := false
		for i := range categories {
			if categories[i].Category.ID == mainID {
				categories[i].IsMain = true
				found = true
			}
		}
		if !found {
			return model.AppListing{}, fmt.Errorf("mainCategoryId must be one of categoryIds")
		}
	}
	app.Categories = categories

	// Alternatives: other listings only, never the listing itself.
	alternatives := make([]model.AppAlternative, 0, len(in.AlternativeIDs))
	seenAlternatives := make(map[int64]bool)
	for _, alternativeID := range in.AlternativeIDs {
		if seenAlternatives[alternativeID] {
			continue
		}
		seenAlternatives[alternativeID] = true
		if existing.ID != 0 && alternativeID == existing.ID {
			return model.AppListing{}, fmt.Errorf("an app cannot be an alternative to itself")
		}
		row, err := s.deps.Store.Queries().GetAppListing(ctx, alternativeID)
		if err != nil {
			if err == sql.ErrNoRows {
				return model.AppListing{}, fmt.Errorf("unknown alternative app %d", alternativeID)
			}
			return model.AppListing{}, fmt.Errorf("validate alternative %d: %w", alternativeID, err)
		}
		alternatives = append(alternatives, model.AppAlternative{ID: row.ID, Slug: row.Slug, Name: row.Name})
	}
	if len(alternatives) > 10 {
		return model.AppListing{}, fmt.Errorf("at most 10 alternatives")
	}
	app.Alternatives = alternatives

	// Social links: known platforms, non-empty values, first wins per platform.
	social := make([]model.AppSocialLink, 0, len(in.SocialLinks))
	seenPlatforms := make(map[string]bool)
	for _, link := range in.SocialLinks {
		platform := strings.ToLower(strings.TrimSpace(link.Platform))
		value := strings.TrimSpace(link.Value)
		if value == "" {
			continue
		}
		if !model.AppSocialPlatforms[platform] {
			return model.AppListing{}, fmt.Errorf("unknown social platform %q", link.Platform)
		}
		if utf8.RuneCountInString(value) > 200 {
			return model.AppListing{}, fmt.Errorf("a social link for %s must be 200 characters or fewer", platform)
		}
		if seenPlatforms[platform] {
			continue
		}
		seenPlatforms[platform] = true
		social = append(social, model.AppSocialLink{Platform: platform, Value: value})
	}
	app.SocialLinks = social

	return app, nil
}

func validHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func validVideoURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return false
	}
	switch strings.ToLower(parsed.Host) {
	case "youtube.com", "www.youtube.com", "youtu.be", "vimeo.com", "player.vimeo.com":
		return true
	}
	return strings.HasSuffix(strings.ToLower(parsed.Path), ".mp4")
}

func validGitHubURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "https" && strings.EqualFold(parsed.Host, "github.com")
}

// appSlug derives the URL slug from a name: lowercase words joined by single
// dashes. A name with no letters or digits at all falls back to "app".
func appSlug(name string) string {
	var builder strings.Builder
	lastDash := true // trims leading separators
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			builder.WriteRune(r)
			lastDash = false
		case !lastDash:
			builder.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.TrimSuffix(builder.String(), "-")
	if len(slug) > 63 {
		slug = strings.TrimSuffix(slug[:63], "-")
	}
	if slug == "" {
		return "app"
	}
	return slug
}

func (s *Server) uniqueAppSlug(ctx context.Context, name string) (string, error) {
	base := appSlug(name)
	for i := 1; ; i++ {
		candidate := base
		if i > 1 {
			candidate = fmt.Sprintf("%s-%d", base, i)
		}
		_, err := s.deps.Store.GetAppListingBySlug(ctx, candidate)
		if err == store.ErrNotFound {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
}
