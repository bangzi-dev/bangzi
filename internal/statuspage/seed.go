package statuspage

import (
	"context"
	"fmt"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// DefaultSlug is the slug of the page a fresh installation starts with.
const DefaultSlug = "default"

// EnsureDefaultPage creates the first page of an installation that has none,
// with every monitor attached, so /status answers before anything is
// configured. It is a no-op once any page exists.
func EnsureDefaultPage(ctx context.Context, st *store.Store) error {
	count, err := st.CountStatusPages(ctx)
	if err != nil {
		return fmt.Errorf("count status pages: %w", err)
	}
	if count > 0 {
		return nil
	}

	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		return fmt.Errorf("list monitors: %w", err)
	}
	group := model.StatusPageGroup{Visible: true, Monitors: make([]model.StatusPageMonitor, 0, len(monitors))}
	for _, monitor := range monitors {
		group.Monitors = append(group.Monitors, model.StatusPageMonitor{MonitorID: monitor.ID})
	}

	if _, err := st.CreateStatusPage(ctx, model.StatusPage{
		Slug:           DefaultSlug,
		Title:          "Status",
		ColorScheme:    model.ColorSchemeAuto,
		BarMode:        model.BarModeDaily,
		BarDays:        defaultBarDays,
		ProbeScope:     model.ProbeScopeLocal,
		AutoRefreshSec: 60,
		Published:      true,
		ShowPoweredBy:  true,
		Groups:         []model.StatusPageGroup{group},
	}); err != nil {
		return fmt.Errorf("create default status page: %w", err)
	}
	return nil
}
