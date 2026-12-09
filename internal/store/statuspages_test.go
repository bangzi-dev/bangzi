package store

import (
	"context"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func seedMonitor(t *testing.T, s *Store, name string) int64 {
	t.Helper()
	id, err := s.CreateMonitor(context.Background(), model.Monitor{
		Name:             name,
		Kind:             model.KindHTTP,
		Target:           "https://" + name + ".example.com",
		IntervalSec:      60,
		TimeoutSec:       5,
		Retries:          1,
		RetryIntervalSec: 5,
		ProbeIDs:         []string{model.LocalProbeID},
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	return id
}

func TestStatusPageLayoutRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	first := seedMonitor(t, s, "api")
	second := seedMonitor(t, s, "web")

	page, err := s.CreateStatusPage(ctx, model.StatusPage{
		Slug: "public", Title: "Public", Published: true,
		ColorScheme: model.ColorSchemeAuto, BarMode: model.BarModeDaily, BarDays: 30,
		ProbeScope: model.ProbeScopeLocal, AutoRefreshSec: 60,
		Groups: []model.StatusPageGroup{
			{Name: "Core", Monitors: []model.StatusPageMonitor{
				{MonitorID: first, CustomName: "API", LinkURL: "https://api.example.com"},
				{MonitorID: second},
			}},
			{Name: "Extras", Visible: false},
		},
		Domains: []string{"status.example.com"},
	})
	if err != nil {
		t.Fatalf("create page: %v", err)
	}
	if page.ID == 0 || len(page.Groups) != 2 {
		t.Fatalf("unexpected page: %+v", page)
	}
	if got := page.Groups[0].Monitors[0]; got.CustomName != "API" || got.LinkURL == "" || got.Weight != 1 {
		t.Errorf("first monitor entry = %+v", got)
	}
	if page.Groups[1].Visible {
		t.Error("a hidden group must stay hidden")
	}
	if len(page.Domains) != 1 || page.Domains[0] != "status.example.com" {
		t.Errorf("domains = %v", page.Domains)
	}

	// Saving reorders by position: the second monitor becomes the first entry
	// of the first group, and the weights follow.
	page.Groups[0].Monitors = []model.StatusPageMonitor{{MonitorID: second}, {MonitorID: first}}
	page.Groups[0].Name = "Renamed"
	page.Domains = nil
	updated, err := s.UpdateStatusPage(ctx, page)
	if err != nil {
		t.Fatalf("update page: %v", err)
	}
	if updated.Groups[0].Name != "Renamed" {
		t.Errorf("group name = %q", updated.Groups[0].Name)
	}
	if updated.Groups[0].Monitors[0].MonitorID != second || updated.Groups[0].Monitors[0].Weight != 1 {
		t.Errorf("reordered monitors = %+v", updated.Groups[0].Monitors)
	}
	if len(updated.Domains) != 0 {
		t.Errorf("domains should have been cleared, got %v", updated.Domains)
	}

	bySlug, err := s.GetStatusPageBySlug(ctx, "public")
	if err != nil {
		t.Fatalf("get by slug: %v", err)
	}
	if bySlug.ID != page.ID {
		t.Errorf("slug lookup returned %d, want %d", bySlug.ID, page.ID)
	}

	if err := s.DeleteStatusPage(ctx, page.ID); err != nil {
		t.Fatalf("delete page: %v", err)
	}
	if _, err := s.GetStatusPage(ctx, page.ID); err != ErrNotFound {
		t.Errorf("deleted page lookup = %v, want ErrNotFound", err)
	}
}

func TestStatusPageLogoIsSeparateFromTheRow(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	page, err := s.CreateStatusPage(ctx, model.StatusPage{Slug: "p", Title: "P", Published: true})
	if err != nil {
		t.Fatalf("create page: %v", err)
	}
	if err := s.UpdateStatusPageLogo(ctx, page.ID, []byte("logo"), "image/png"); err != nil {
		t.Fatalf("set logo: %v", err)
	}

	page.Title = "Renamed"
	saved, err := s.UpdateStatusPage(ctx, page)
	if err != nil {
		t.Fatalf("update page: %v", err)
	}
	if string(saved.Logo) != "logo" || saved.LogoMIME != "image/png" {
		t.Errorf("saving the page dropped the logo: %q %q", saved.Logo, saved.LogoMIME)
	}
}

func TestBatchAggregatesCoverEveryMonitor(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	first := seedMonitor(t, s, "api")
	second := seedMonitor(t, s, "web")
	now := time.Now().UTC()

	for _, id := range []int64{first, second} {
		for i := 0; i < 4; i++ {
			latency := int64(10)
			if err := s.InsertCheckResult(ctx, model.CheckResult{
				MonitorID: id, ProbeID: model.LocalProbeID,
				At: now.Add(-time.Duration(i) * time.Minute), OK: i != 0, LatencyMs: &latency,
			}); err != nil {
				t.Fatalf("insert result: %v", err)
			}
		}
	}

	ids := []int64{first, second}
	points, err := s.UptimeSummaryForMonitors(ctx, ids, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("uptime summary: %v", err)
	}
	if len(points) != 2 {
		t.Fatalf("expected one point per monitor, got %+v", points)
	}
	for _, point := range points {
		if point.Total != 4 || point.OK != 3 {
			t.Errorf("point = %+v, want 3 of 4", point)
		}
	}

	daily, err := s.DailyUptimeForMonitors(ctx, ids, now.AddDate(0, 0, -1), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("daily uptime: %v", err)
	}
	if len(daily) != 2 {
		t.Fatalf("expected one day per monitor, got %+v", daily)
	}

	beats, err := s.RecentBeatsForMonitors(ctx, ids, now.Add(-time.Hour), now.Add(time.Minute), 2)
	if err != nil {
		t.Fatalf("recent beats: %v", err)
	}
	if len(beats) != 4 {
		t.Fatalf("expected two beats per monitor, got %d", len(beats))
	}
	for i := 0; i < len(beats); i += 2 {
		if !beats[i].At.After(beats[i+1].At) {
			t.Errorf("beats must come back newest first: %v then %v", beats[i].At, beats[i+1].At)
		}
	}
}

func TestIncidentHistoryWalksBackwards(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	monitorID := seedMonitor(t, s, "api")
	now := time.Now().UTC()

	for i := 0; i < 3; i++ {
		id, err := s.CreateIncident(ctx, model.Incident{
			MonitorID: monitorID, ProbeID: model.LocalProbeID,
			StartedAt: now.Add(-time.Duration(i) * time.Hour),
		})
		if err != nil {
			t.Fatalf("create incident: %v", err)
		}
		resolved := now.Add(-time.Duration(i)*time.Hour + time.Minute)
		if err := s.ResolveIncident(ctx, id, resolved); err != nil {
			t.Fatalf("resolve incident: %v", err)
		}
	}

	first, err := s.ListIncidentHistoryForMonitors(ctx, []int64{monitorID}, now.Add(time.Minute), 2)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(first) != 2 {
		t.Fatalf("expected the page size, got %d", len(first))
	}
	older, err := s.ListIncidentHistoryForMonitors(ctx, []int64{monitorID}, first[len(first)-1].StartedAt, 2)
	if err != nil {
		t.Fatalf("history page 2: %v", err)
	}
	if len(older) != 1 {
		t.Fatalf("expected the remaining incident, got %d", len(older))
	}
	if !older[0].StartedAt.Before(first[len(first)-1].StartedAt) {
		t.Error("the cursor must walk backwards")
	}
}
