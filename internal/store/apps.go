package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// CreateAppListing inserts a listing together with its categories,
// alternatives and social links. Screenshots and the icon are separate
// calls, exactly like a status page logo.
func (s *Store) CreateAppListing(ctx context.Context, app model.AppListing) (model.AppListing, error) {
	now := time.Now().UTC()
	if app.CreatedAt.IsZero() {
		app.CreatedAt = now
	}
	app.UpdatedAt = now
	if app.Status == "" {
		app.Status = model.AppStatusDraft
	}

	var id int64
	err := s.WithTx(ctx, func(q *dbgen.Queries) error {
		created, err := q.CreateAppListing(ctx, appCreateParams(app))
		if err != nil {
			return fmt.Errorf("create app listing: %w", err)
		}
		id = created
		return writeAppRelations(ctx, q, id, app)
	})
	if err != nil {
		return model.AppListing{}, err
	}
	return s.GetAppListing(ctx, id)
}

// GetAppListing loads one listing with its relations and icon bytes.
func (s *Store) GetAppListing(ctx context.Context, id int64) (model.AppListing, error) {
	row, err := s.queries.GetAppListing(ctx, id)
	if err != nil {
		return model.AppListing{}, wrapNotFound(err)
	}
	return s.hydrateApp(ctx, appFromRow(row, true))
}

// GetAppListingBySlug loads one listing by its URL slug.
func (s *Store) GetAppListingBySlug(ctx context.Context, slug string) (model.AppListing, error) {
	row, err := s.queries.GetAppListingBySlug(ctx, slug)
	if err != nil {
		return model.AppListing{}, wrapNotFound(err)
	}
	return s.hydrateApp(ctx, appFromRow(row, true))
}

// ListAppListings returns every listing without icon bytes, which is all a
// list view needs. HasIcon still reports whether an icon exists.
func (s *Store) ListAppListings(ctx context.Context) ([]model.AppListing, error) {
	rows, err := s.queries.ListAppListings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app listings: %w", err)
	}
	out := make([]model.AppListing, 0, len(rows))
	for _, row := range rows {
		page, err := s.hydrateApp(ctx, appFromRow(row, false))
		if err != nil {
			return nil, err
		}
		out = append(out, page)
	}
	return out, nil
}

// UpdateAppListing overwrites the listing and replaces its categories,
// alternatives and social links. The icon, screenshots and status are
// untouched: each has its own call.
func (s *Store) UpdateAppListing(ctx context.Context, app model.AppListing) (model.AppListing, error) {
	app.UpdatedAt = time.Now().UTC()
	err := s.WithTx(ctx, func(q *dbgen.Queries) error {
		if err := q.UpdateAppListing(ctx, appUpdateParams(app)); err != nil {
			return fmt.Errorf("update app listing: %w", err)
		}
		return writeAppRelations(ctx, q, app.ID, app)
	})
	if err != nil {
		return model.AppListing{}, err
	}
	return s.GetAppListing(ctx, app.ID)
}

// UpdateAppIcon replaces the icon bytes; nil data clears it.
func (s *Store) UpdateAppIcon(ctx context.Context, id int64, data []byte, mime string, width, height int) error {
	return s.queries.UpdateAppIcon(ctx, dbgen.UpdateAppIconParams{
		Icon:       data,
		IconMime:   mime,
		IconWidth:  int64(width),
		IconHeight: int64(height),
		UpdatedAt:  fmtTime(time.Now().UTC()),
		ID:         id,
	})
}

// SetAppListingStatus moves the lifecycle. submittedAt/publishedAt are set
// by the caller so a re-publish keeps the original first-submitted time.
func (s *Store) SetAppListingStatus(ctx context.Context, id int64, status model.AppStatus, submittedAt, publishedAt *time.Time) error {
	return s.queries.SetAppListingStatus(ctx, dbgen.SetAppListingStatusParams{
		Status:      string(status),
		SubmittedAt: fmtTimePtr(submittedAt),
		PublishedAt: fmtTimePtr(publishedAt),
		UpdatedAt:   fmtTime(time.Now().UTC()),
		ID:          id,
	})
}

// DeleteAppListing removes a listing and everything hanging off it.
func (s *Store) DeleteAppListing(ctx context.Context, id int64) error {
	return s.queries.DeleteAppListing(ctx, id)
}

// SearchAppListings finds listings by name for the alternatives picker.
func (s *Store) SearchAppListings(ctx context.Context, excludeID int64, query string) ([]model.AppAlternative, error) {
	trimmed := strings.TrimSpace(query)
	rows, err := s.queries.SearchAppListings(ctx, dbgen.SearchAppListingsParams{
		ID:      excludeID,
		Column2: &trimmed,
	})
	if err != nil {
		return nil, fmt.Errorf("search app listings: %w", err)
	}
	out := make([]model.AppAlternative, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.AppAlternative{ID: row.ID, Slug: row.Slug, Name: row.Name})
	}
	return out, nil
}

// ListAppCategories returns the active catalogue in picker order.
func (s *Store) ListAppCategories(ctx context.Context) ([]model.AppCategory, error) {
	rows, err := s.queries.ListAppCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app categories: %w", err)
	}
	out := make([]model.AppCategory, 0, len(rows))
	for _, row := range rows {
		out = append(out, appCategoryFromRow(row))
	}
	return out, nil
}

// GetAppCategory loads one category; used to validate form input.
func (s *Store) GetAppCategory(ctx context.Context, id int64) (model.AppCategory, error) {
	row, err := s.queries.GetAppCategory(ctx, id)
	if err != nil {
		return model.AppCategory{}, wrapNotFound(err)
	}
	return appCategoryFromRow(row), nil
}

// AddAppScreenshot appends a screenshot at the next position.
func (s *Store) AddAppScreenshot(ctx context.Context, appID int64, data []byte, mime string, width, height int) (model.AppScreenshot, error) {
	var shot model.AppScreenshot
	err := s.WithTx(ctx, func(q *dbgen.Queries) error {
		existing, err := q.ListAppScreenshots(ctx, appID)
		if err != nil {
			return fmt.Errorf("list app screenshots: %w", err)
		}
		if len(existing) >= model.AppMaxScreenshots {
			return fmt.Errorf("an app listing holds at most %d screenshots", model.AppMaxScreenshots)
		}
		now := time.Now().UTC()
		id, err := q.CreateAppScreenshot(ctx, dbgen.CreateAppScreenshotParams{
			AppID:     appID,
			Position:  int64(len(existing) + 1),
			Data:      data,
			Mime:      mime,
			Width:     int64(width),
			Height:    int64(height),
			SizeBytes: int64(len(data)),
			CreatedAt: fmtTime(now),
		})
		if err != nil {
			return fmt.Errorf("create app screenshot: %w", err)
		}
		shot = model.AppScreenshot{
			ID: id, AppID: appID, Position: len(existing) + 1, MIME: mime,
			Width: width, Height: height, SizeBytes: int64(len(data)), CreatedAt: now,
		}
		return nil
	})
	return shot, err
}

// GetAppScreenshot returns one screenshot's bytes and metadata.
func (s *Store) GetAppScreenshot(ctx context.Context, appID, screenshotID int64) (model.AppScreenshot, []byte, error) {
	row, err := s.queries.GetAppScreenshot(ctx, dbgen.GetAppScreenshotParams{ID: screenshotID, AppID: appID})
	if err != nil {
		return model.AppScreenshot{}, nil, wrapNotFound(err)
	}
	return appScreenshotFromRow(row), row.Data, nil
}

// DeleteAppScreenshot removes one screenshot and closes the position gap.
func (s *Store) DeleteAppScreenshot(ctx context.Context, appID, screenshotID int64) error {
	return s.WithTx(ctx, func(q *dbgen.Queries) error {
		if err := q.DeleteAppScreenshot(ctx, dbgen.DeleteAppScreenshotParams{ID: screenshotID, AppID: appID}); err != nil {
			return fmt.Errorf("delete app screenshot: %w", err)
		}
		return rewriteScreenshotPositions(ctx, q, appID)
	})
}

// ReorderAppScreenshots rewrites positions from the order given. Every
// current screenshot must appear exactly once.
func (s *Store) ReorderAppScreenshots(ctx context.Context, appID int64, orderedIDs []int64) error {
	return s.WithTx(ctx, func(q *dbgen.Queries) error {
		existing, err := q.ListAppScreenshots(ctx, appID)
		if err != nil {
			return fmt.Errorf("list app screenshots: %w", err)
		}
		if len(existing) != len(orderedIDs) {
			return fmt.Errorf("reorder must name every screenshot exactly once")
		}
		known := make(map[int64]bool, len(existing))
		for _, row := range existing {
			known[row.ID] = true
		}
		seen := make(map[int64]bool, len(orderedIDs))
		for _, id := range orderedIDs {
			if !known[id] || seen[id] {
				return fmt.Errorf("reorder must name every screenshot exactly once")
			}
			seen[id] = true
		}
		// Positions are unique per app, so park every row at its own slot
		// above the range first, then assign 1..N without a collision.
		for index, id := range orderedIDs {
			if err := q.UpdateAppScreenshotPosition(ctx, dbgen.UpdateAppScreenshotPositionParams{
				Position: int64(1000 + index),
				ID:       id,
				AppID:    appID,
			}); err != nil {
				return fmt.Errorf("park screenshot %d: %w", id, err)
			}
		}
		for index, id := range orderedIDs {
			if err := q.UpdateAppScreenshotPosition(ctx, dbgen.UpdateAppScreenshotPositionParams{
				Position: int64(index + 1),
				ID:       id,
				AppID:    appID,
			}); err != nil {
				return fmt.Errorf("move screenshot %d: %w", id, err)
			}
		}
		return nil
	})
}

func rewriteScreenshotPositions(ctx context.Context, q *dbgen.Queries, appID int64) error {
	rows, err := q.ListAppScreenshots(ctx, appID)
	if err != nil {
		return fmt.Errorf("list app screenshots: %w", err)
	}
	// Park above the range first: deleting position 2 of 3 must not collide
	// with the row moving from 3 into 2.
	for _, row := range rows {
		if err := q.UpdateAppScreenshotPosition(ctx, dbgen.UpdateAppScreenshotPositionParams{
			Position: row.Position + 1000,
			ID:       row.ID,
			AppID:    appID,
		}); err != nil {
			return fmt.Errorf("park screenshot %d: %w", row.ID, err)
		}
	}
	for index, row := range rows {
		if err := q.UpdateAppScreenshotPosition(ctx, dbgen.UpdateAppScreenshotPositionParams{
			Position: int64(index + 1),
			ID:       row.ID,
			AppID:    appID,
		}); err != nil {
			return fmt.Errorf("move screenshot %d: %w", row.ID, err)
		}
	}
	return nil
}

// hydrateApp attaches screenshots (metadata), categories, alternatives and
// social links to a listing row.
func (s *Store) hydrateApp(ctx context.Context, app model.AppListing) (model.AppListing, error) {
	screenshots, err := s.queries.ListAppScreenshots(ctx, app.ID)
	if err != nil {
		return model.AppListing{}, fmt.Errorf("list app screenshots: %w", err)
	}
	categories, err := s.queries.ListAppCategoryAssignments(ctx, app.ID)
	if err != nil {
		return model.AppListing{}, fmt.Errorf("list app category assignments: %w", err)
	}
	alternatives, err := s.queries.ListAppAlternatives(ctx, app.ID)
	if err != nil {
		return model.AppListing{}, fmt.Errorf("list app alternatives: %w", err)
	}
	social, err := s.queries.ListAppSocialLinks(ctx, app.ID)
	if err != nil {
		return model.AppListing{}, fmt.Errorf("list app social links: %w", err)
	}

	app.Screenshots = make([]model.AppScreenshot, 0, len(screenshots))
	for _, row := range screenshots {
		app.Screenshots = append(app.Screenshots, model.AppScreenshot{
			ID: row.ID, AppID: row.AppID, Position: int(row.Position), MIME: row.Mime,
			Width: int(row.Width), Height: int(row.Height), SizeBytes: row.SizeBytes,
			CreatedAt: parseTime(row.CreatedAt),
		})
	}
	app.Categories = make([]model.AppCategoryAssignment, 0, len(categories))
	for _, row := range categories {
		app.Categories = append(app.Categories, model.AppCategoryAssignment{
			Category: model.AppCategory{ID: row.ID, Slug: row.Slug, Name: row.Name, Icon: row.Icon},
			IsMain:   intToBool(row.IsMain),
			Position: int(row.Position),
		})
	}
	app.Alternatives = make([]model.AppAlternative, 0, len(alternatives))
	for _, row := range alternatives {
		app.Alternatives = append(app.Alternatives, model.AppAlternative{
			ID: row.ID, Slug: row.Slug, Name: row.Name, Position: int(row.Position),
		})
	}
	app.SocialLinks = make([]model.AppSocialLink, 0, len(social))
	for _, row := range social {
		app.SocialLinks = append(app.SocialLinks, model.AppSocialLink{
			Platform: row.Platform, Value: row.Value, Position: int(row.Position),
		})
	}
	return app, nil
}

// writeAppRelations replaces categories, alternatives and social links.
// Positions are rewritten from arrival order, so callers keep the slices in
// display order (the same rule as status page layout).
func writeAppRelations(ctx context.Context, q *dbgen.Queries, appID int64, app model.AppListing) error {
	if err := q.DeleteAppCategoryAssignmentsForApp(ctx, appID); err != nil {
		return fmt.Errorf("clear app categories: %w", err)
	}
	if err := q.DeleteAppAlternativesForApp(ctx, appID); err != nil {
		return fmt.Errorf("clear app alternatives: %w", err)
	}
	if err := q.DeleteAppSocialLinksForApp(ctx, appID); err != nil {
		return fmt.Errorf("clear app social links: %w", err)
	}
	for index, assignment := range app.Categories {
		if _, err := q.CreateAppCategoryAssignment(ctx, dbgen.CreateAppCategoryAssignmentParams{
			AppID:      appID,
			CategoryID: assignment.Category.ID,
			IsMain:     boolToInt(assignment.IsMain),
			Position:   int64(index + 1),
		}); err != nil {
			return fmt.Errorf("attach category %d: %w", assignment.Category.ID, err)
		}
	}
	for index, alternative := range app.Alternatives {
		if _, err := q.CreateAppAlternative(ctx, dbgen.CreateAppAlternativeParams{
			AppID:            appID,
			AlternativeAppID: alternative.ID,
			Position:         int64(index + 1),
		}); err != nil {
			return fmt.Errorf("attach alternative %d: %w", alternative.ID, err)
		}
	}
	for index, link := range app.SocialLinks {
		if _, err := q.CreateAppSocialLink(ctx, dbgen.CreateAppSocialLinkParams{
			AppID:    appID,
			Platform: link.Platform,
			Value:    link.Value,
			Position: int64(index + 1),
		}); err != nil {
			return fmt.Errorf("attach social link %q: %w", link.Platform, err)
		}
	}
	return nil
}

func appCreateParams(app model.AppListing) dbgen.CreateAppListingParams {
	return dbgen.CreateAppListingParams{
		Slug:           app.Slug,
		Name:           app.Name,
		Tagline:        app.Tagline,
		Description:    app.Description,
		Developer:      app.Developer,
		SubmittedBy:    app.SubmittedBy,
		Status:         string(app.Status),
		VideoUrl:       app.VideoURL,
		Website:        app.Website,
		AppgalleryUrl:  app.AppGalleryURL,
		Pricing:        string(app.Pricing),
		Languages:      marshalJSONList(app.Languages),
		Devices:        marshalJSONList(app.Devices),
		IsOpenSource:   boolToInt(app.IsOpenSource),
		GithubUrl:      app.GitHubURL,
		WorksOffline:   boolToInt(app.WorksOffline),
		DiscountOffer:  app.DiscountOffer,
		DiscountCode:   app.DiscountCode,
		DiscountEndsOn: fmtTimePtr(app.DiscountEndsOn),
		BadgeEnabled:   boolToInt(app.BadgeEnabled),
		BadgeTheme:     app.BadgeTheme,
		CreatedAt:      fmtTime(app.CreatedAt),
		UpdatedAt:      fmtTime(app.UpdatedAt),
	}
}

func appUpdateParams(app model.AppListing) dbgen.UpdateAppListingParams {
	return dbgen.UpdateAppListingParams{
		Slug:           app.Slug,
		Name:           app.Name,
		Tagline:        app.Tagline,
		Description:    app.Description,
		Developer:      app.Developer,
		VideoUrl:       app.VideoURL,
		Website:        app.Website,
		AppgalleryUrl:  app.AppGalleryURL,
		Pricing:        string(app.Pricing),
		Languages:      marshalJSONList(app.Languages),
		Devices:        marshalJSONList(app.Devices),
		IsOpenSource:   boolToInt(app.IsOpenSource),
		GithubUrl:      app.GitHubURL,
		WorksOffline:   boolToInt(app.WorksOffline),
		DiscountOffer:  app.DiscountOffer,
		DiscountCode:   app.DiscountCode,
		DiscountEndsOn: fmtTimePtr(app.DiscountEndsOn),
		BadgeEnabled:   boolToInt(app.BadgeEnabled),
		BadgeTheme:     app.BadgeTheme,
		UpdatedAt:      fmtTime(app.UpdatedAt),
		ID:             app.ID,
	}
}

func appFromRow(row dbgen.App, withIcon bool) model.AppListing {
	app := model.AppListing{
		ID:             row.ID,
		Slug:           row.Slug,
		Name:           row.Name,
		Tagline:        row.Tagline,
		Description:    row.Description,
		Developer:      row.Developer,
		SubmittedBy:    row.SubmittedBy,
		Status:         model.AppStatus(row.Status),
		IconMIME:       row.IconMime,
		IconWidth:      int(row.IconWidth),
		IconHeight:     int(row.IconHeight),
		HasIcon:        len(row.Icon) > 0,
		VideoURL:       row.VideoUrl,
		Website:        row.Website,
		AppGalleryURL:  row.AppgalleryUrl,
		Pricing:        model.PricingModel(row.Pricing),
		Languages:      unmarshalJSONList[string](row.Languages),
		Devices:        unmarshalJSONList[string](row.Devices),
		IsOpenSource:   intToBool(row.IsOpenSource),
		GitHubURL:      row.GithubUrl,
		WorksOffline:   intToBool(row.WorksOffline),
		DiscountOffer:  row.DiscountOffer,
		DiscountCode:   row.DiscountCode,
		DiscountEndsOn: parseTimePtr(row.DiscountEndsOn),
		BadgeEnabled:   intToBool(row.BadgeEnabled),
		BadgeTheme:     row.BadgeTheme,
		SubmittedAt:    parseTimePtr(row.SubmittedAt),
		PublishedAt:    parseTimePtr(row.PublishedAt),
		CreatedAt:      parseTime(row.CreatedAt),
		UpdatedAt:      parseTime(row.UpdatedAt),
	}
	if withIcon {
		app.Icon = row.Icon
	}
	return app
}

func appCategoryFromRow(row dbgen.AppCategory) model.AppCategory {
	return model.AppCategory{
		ID: row.ID, Slug: row.Slug, Name: row.Name, Icon: row.Icon,
		SortOrder: int(row.SortOrder), Active: intToBool(row.Active),
	}
}

func appScreenshotFromRow(row dbgen.AppScreenshot) model.AppScreenshot {
	return model.AppScreenshot{
		ID: row.ID, AppID: row.AppID, Position: int(row.Position), MIME: row.Mime,
		Width: int(row.Width), Height: int(row.Height), SizeBytes: row.SizeBytes,
		CreatedAt: parseTime(row.CreatedAt),
	}
}
