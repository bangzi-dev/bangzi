package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// CreateStatusPage inserts a page together with its layout and domains.
func (s *Store) CreateStatusPage(ctx context.Context, page model.StatusPage) (model.StatusPage, error) {
	now := time.Now().UTC()
	if page.CreatedAt.IsZero() {
		page.CreatedAt = now
	}
	page.UpdatedAt = now

	var id int64
	err := s.WithTx(ctx, func(q *dbgen.Queries) error {
		created, err := q.CreateStatusPage(ctx, dbgen.CreateStatusPageParams{
			Slug:                  page.Slug,
			Title:                 page.Title,
			Description:           page.Description,
			FooterText:            page.FooterText,
			Logo:                  page.Logo,
			LogoMime:              page.LogoMIME,
			ThemeID:               page.ThemeID,
			ColorScheme:           page.ColorScheme,
			Published:             boolToInt(page.Published),
			SearchEngineIndex:     boolToInt(page.SearchEngineIndex),
			PasswordHash:          page.PasswordHash,
			ShowTags:              boolToInt(page.ShowTags),
			ShowPoweredBy:         boolToInt(page.ShowPoweredBy),
			ShowCertificateExpiry: boolToInt(page.ShowCertificateExpiry),
			ShowOnlyLastHeartbeat: boolToInt(page.ShowOnlyLastHeartbeat),
			BarMode:               page.BarMode,
			BarDays:               int64(page.BarDays),
			ProbeScope:            page.ProbeScope,
			AutoRefreshSec:        int64(page.AutoRefreshSec),
			CustomCss:             page.CustomCSS,
			AnalyticsType:         page.AnalyticsType,
			AnalyticsID:           page.AnalyticsID,
			AnalyticsScriptUrl:    page.AnalyticsScriptURL,
			RssTitle:              page.RSSTitle,
			Language:              page.Language,
			CreatedAt:             fmtTime(page.CreatedAt),
			UpdatedAt:             fmtTime(page.UpdatedAt),
		})
		if err != nil {
			return fmt.Errorf("create status page: %w", err)
		}
		id = created
		return writeLayout(ctx, q, id, page)
	})
	if err != nil {
		return model.StatusPage{}, err
	}
	return s.GetStatusPage(ctx, id)
}

// GetStatusPage loads one page with its groups, monitors and domains.
func (s *Store) GetStatusPage(ctx context.Context, id int64) (model.StatusPage, error) {
	row, err := s.queries.GetStatusPage(ctx, id)
	if err != nil {
		return model.StatusPage{}, wrapNotFound(err)
	}
	return s.hydrate(ctx, statusPageFromRow(row))
}

// GetStatusPageBySlug loads one page by its slug.
func (s *Store) GetStatusPageBySlug(ctx context.Context, slug string) (model.StatusPage, error) {
	row, err := s.queries.GetStatusPageBySlug(ctx, slug)
	if err != nil {
		return model.StatusPage{}, wrapNotFound(err)
	}
	return s.hydrate(ctx, statusPageFromRow(row))
}

// GetStatusPageByDomain loads the page served on a custom domain.
func (s *Store) GetStatusPageByDomain(ctx context.Context, domain string) (model.StatusPage, error) {
	row, err := s.queries.GetStatusPageByDomain(ctx, domain)
	if err != nil {
		return model.StatusPage{}, wrapNotFound(err)
	}
	return s.hydrate(ctx, statusPageFromRow(row))
}

// ListStatusPages returns every page without its layout, which is all a list
// view needs.
func (s *Store) ListStatusPages(ctx context.Context) ([]model.StatusPage, error) {
	rows, err := s.queries.ListStatusPages(ctx)
	if err != nil {
		return nil, fmt.Errorf("list status pages: %w", err)
	}
	out := make([]model.StatusPage, 0, len(rows))
	for _, row := range rows {
		out = append(out, statusPageFromRow(row))
	}
	return out, nil
}

// ListStatusPagesWithLayout returns every page with its groups, monitors and
// domains, which is what the console lists and edits.
func (s *Store) ListStatusPagesWithLayout(ctx context.Context) ([]model.StatusPage, error) {
	pages, err := s.ListStatusPages(ctx)
	if err != nil {
		return nil, err
	}
	for i, page := range pages {
		if pages[i], err = s.hydrate(ctx, page); err != nil {
			return nil, err
		}
	}
	return pages, nil
}

// CountStatusPages returns how many pages exist.
func (s *Store) CountStatusPages(ctx context.Context) (int64, error) {
	return s.queries.CountStatusPages(ctx)
}

// UpdateStatusPage overwrites a page and replaces its layout and domains. The
// logo is untouched: it is written through UpdateStatusPageLogo.
func (s *Store) UpdateStatusPage(ctx context.Context, page model.StatusPage) (model.StatusPage, error) {
	page.UpdatedAt = time.Now().UTC()
	err := s.WithTx(ctx, func(q *dbgen.Queries) error {
		if err := q.UpdateStatusPage(ctx, dbgen.UpdateStatusPageParams{
			Slug:                  page.Slug,
			Title:                 page.Title,
			Description:           page.Description,
			FooterText:            page.FooterText,
			ThemeID:               page.ThemeID,
			ColorScheme:           page.ColorScheme,
			Published:             boolToInt(page.Published),
			SearchEngineIndex:     boolToInt(page.SearchEngineIndex),
			PasswordHash:          page.PasswordHash,
			ShowTags:              boolToInt(page.ShowTags),
			ShowPoweredBy:         boolToInt(page.ShowPoweredBy),
			ShowCertificateExpiry: boolToInt(page.ShowCertificateExpiry),
			ShowOnlyLastHeartbeat: boolToInt(page.ShowOnlyLastHeartbeat),
			BarMode:               page.BarMode,
			BarDays:               int64(page.BarDays),
			ProbeScope:            page.ProbeScope,
			AutoRefreshSec:        int64(page.AutoRefreshSec),
			CustomCss:             page.CustomCSS,
			AnalyticsType:         page.AnalyticsType,
			AnalyticsID:           page.AnalyticsID,
			AnalyticsScriptUrl:    page.AnalyticsScriptURL,
			RssTitle:              page.RSSTitle,
			Language:              page.Language,
			UpdatedAt:             fmtTime(page.UpdatedAt),
			ID:                    page.ID,
		}); err != nil {
			return fmt.Errorf("update status page: %w", err)
		}
		return writeLayout(ctx, q, page.ID, page)
	})
	if err != nil {
		return model.StatusPage{}, err
	}
	return s.GetStatusPage(ctx, page.ID)
}

// UpdateStatusPageLogo replaces the logo bytes; nil data clears it.
func (s *Store) UpdateStatusPageLogo(ctx context.Context, id int64, data []byte, mime string) error {
	return s.queries.UpdateStatusPageLogo(ctx, dbgen.UpdateStatusPageLogoParams{
		Logo:      data,
		LogoMime:  mime,
		UpdatedAt: fmtTime(time.Now().UTC()),
		ID:        id,
	})
}

// DeleteStatusPage removes a page and everything hanging off it.
func (s *Store) DeleteStatusPage(ctx context.Context, id int64) error {
	return s.queries.DeleteStatusPage(ctx, id)
}

// ListStatusPageDomainSlugs maps every custom domain to the slug of the page
// served on it, which is what host based routing matches against.
func (s *Store) ListStatusPageDomainSlugs(ctx context.Context) (map[string]string, error) {
	rows, err := s.queries.ListStatusPageDomainSlugs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list status page domains: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[strings.ToLower(row.Domain)] = row.Slug
	}
	return out, nil
}

// hydrate attaches the groups, monitors and domains of a page.
func (s *Store) hydrate(ctx context.Context, page model.StatusPage) (model.StatusPage, error) {
	groups, err := s.queries.ListStatusPageGroups(ctx, page.ID)
	if err != nil {
		return model.StatusPage{}, fmt.Errorf("list status page groups: %w", err)
	}
	monitors, err := s.queries.ListStatusPageMonitors(ctx, page.ID)
	if err != nil {
		return model.StatusPage{}, fmt.Errorf("list status page monitors: %w", err)
	}
	domains, err := s.queries.ListStatusPageDomains(ctx, page.ID)
	if err != nil {
		return model.StatusPage{}, fmt.Errorf("list status page domains: %w", err)
	}

	byGroup := make(map[int64][]model.StatusPageMonitor, len(groups))
	for _, row := range monitors {
		byGroup[row.GroupID] = append(byGroup[row.GroupID], model.StatusPageMonitor{
			ID:         row.ID,
			GroupID:    row.GroupID,
			MonitorID:  row.MonitorID,
			Weight:     int(row.Weight),
			CustomName: row.CustomName,
			LinkURL:    row.LinkUrl,
		})
	}

	page.Groups = make([]model.StatusPageGroup, 0, len(groups))
	for _, row := range groups {
		page.Groups = append(page.Groups, model.StatusPageGroup{
			ID:       row.ID,
			Name:     row.Name,
			Weight:   int(row.Weight),
			Visible:  intToBool(row.Visible),
			Monitors: byGroup[row.ID],
		})
	}
	page.Domains = make([]string, 0, len(domains))
	for _, row := range domains {
		page.Domains = append(page.Domains, row.Domain)
	}
	return page, nil
}

// writeLayout replaces the groups, monitors and domains of a page. Positions
// are rewritten from the order they arrive in, so a caller only has to keep the
// slices in the order the operator dragged them into.
func writeLayout(ctx context.Context, q *dbgen.Queries, pageID int64, page model.StatusPage) error {
	if err := q.DeleteStatusPageMonitorsForPage(ctx, pageID); err != nil {
		return fmt.Errorf("clear status page monitors: %w", err)
	}
	if err := q.DeleteStatusPageGroupsForPage(ctx, pageID); err != nil {
		return fmt.Errorf("clear status page groups: %w", err)
	}
	if err := q.DeleteStatusPageDomainsForPage(ctx, pageID); err != nil {
		return fmt.Errorf("clear status page domains: %w", err)
	}

	for groupIndex, group := range page.Groups {
		groupID, err := q.CreateStatusPageGroup(ctx, dbgen.CreateStatusPageGroupParams{
			StatusPageID: pageID,
			Name:         group.Name,
			Weight:       int64(groupIndex + 1),
			Visible:      boolToInt(group.Visible),
		})
		if err != nil {
			return fmt.Errorf("create status page group: %w", err)
		}
		for monitorIndex, entry := range group.Monitors {
			if _, err := q.CreateStatusPageMonitor(ctx, dbgen.CreateStatusPageMonitorParams{
				GroupID:    groupID,
				MonitorID:  entry.MonitorID,
				Weight:     int64(monitorIndex + 1),
				CustomName: entry.CustomName,
				LinkUrl:    entry.LinkURL,
			}); err != nil {
				return fmt.Errorf("attach monitor %d: %w", entry.MonitorID, err)
			}
		}
	}

	for _, domain := range page.Domains {
		if _, err := q.CreateStatusPageDomain(ctx, dbgen.CreateStatusPageDomainParams{
			StatusPageID: pageID,
			Domain:       domain,
		}); err != nil {
			return fmt.Errorf("add domain %q: %w", domain, err)
		}
	}
	return nil
}

func statusPageFromRow(row dbgen.StatusPage) model.StatusPage {
	return model.StatusPage{
		ID:                    row.ID,
		Slug:                  row.Slug,
		Title:                 row.Title,
		Description:           row.Description,
		FooterText:            row.FooterText,
		Logo:                  row.Logo,
		LogoMIME:              row.LogoMime,
		ThemeID:               row.ThemeID,
		ColorScheme:           row.ColorScheme,
		Published:             intToBool(row.Published),
		SearchEngineIndex:     intToBool(row.SearchEngineIndex),
		PasswordHash:          row.PasswordHash,
		ShowTags:              intToBool(row.ShowTags),
		ShowPoweredBy:         intToBool(row.ShowPoweredBy),
		ShowCertificateExpiry: intToBool(row.ShowCertificateExpiry),
		ShowOnlyLastHeartbeat: intToBool(row.ShowOnlyLastHeartbeat),
		BarMode:               row.BarMode,
		BarDays:               int(row.BarDays),
		ProbeScope:            row.ProbeScope,
		AutoRefreshSec:        int(row.AutoRefreshSec),
		CustomCSS:             row.CustomCss,
		AnalyticsType:         row.AnalyticsType,
		AnalyticsID:           row.AnalyticsID,
		AnalyticsScriptURL:    row.AnalyticsScriptUrl,
		RSSTitle:              row.RssTitle,
		Language:              row.Language,
		CreatedAt:             parseTime(row.CreatedAt),
		UpdatedAt:             parseTime(row.UpdatedAt),
	}
}

// placeholders renders the bind markers for an IN list of the given size.
func placeholders(n int) string {
	if n <= 0 {
		return "NULL"
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
