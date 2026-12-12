package metrics

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// countingSource stands in for the store and counts how often it is asked.
type countingSource struct {
	monitors  []model.Monitor
	states    []model.MonitorState
	uptime    []store.UptimePoint
	incidents int64
	calls     int
}

func (c *countingSource) ListMonitors(context.Context) ([]model.Monitor, error) {
	c.calls++
	return c.monitors, nil
}

func (c *countingSource) ListMonitorStates(context.Context) ([]model.MonitorState, error) {
	c.calls++
	return c.states, nil
}

func (c *countingSource) UptimeSummary(context.Context, time.Time, time.Time) ([]store.UptimePoint, error) {
	c.calls++
	return c.uptime, nil
}

func (c *countingSource) CountOpenIncidents(context.Context) (int64, error) {
	c.calls++
	return c.incidents, nil
}

// The scrape also exposes the process's own runtime heap, so an operator
// can tell live heap apart from memory the runtime is merely retaining.
func TestRenderExposesRuntimeMemorySeries(t *testing.T) {
	body, err := Render(context.Background(), &countingSource{}, time.Now())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	out := string(body)

	values := make(map[string]float64)
	for _, line := range strings.Split(out, "\n") {
		name, value, ok := strings.Cut(line, " ")
		if !ok || strings.HasPrefix(name, "#") {
			continue
		}
		if v, err := strconv.ParseFloat(value, 64); err == nil {
			values[name] = v
		}
	}

	alloc, ok := values["bangzi_go_heap_alloc_bytes"]
	if !ok {
		t.Fatal("bangzi_go_heap_alloc_bytes is missing")
	}
	if alloc <= 0 {
		t.Fatalf("bangzi_go_heap_alloc_bytes = %v, want a positive live-heap reading", alloc)
	}
	sys, ok := values["bangzi_go_heap_sys_bytes"]
	if !ok {
		t.Fatal("bangzi_go_heap_sys_bytes is missing")
	}
	if sys < alloc {
		t.Fatalf("bangzi_go_heap_sys_bytes = %v < alloc %v", sys, alloc)
	}
	idle, ok := values["bangzi_go_heap_idle_bytes"]
	if !ok {
		t.Fatal("bangzi_go_heap_idle_bytes is missing")
	}
	if idle < 0 || idle > sys {
		t.Fatalf("bangzi_go_heap_idle_bytes = %v, want within [0, sys=%v]", idle, sys)
	}
	for _, want := range []string{
		"# TYPE bangzi_go_heap_alloc_bytes gauge",
		"# TYPE bangzi_go_heap_sys_bytes gauge",
		"# TYPE bangzi_go_heap_idle_bytes gauge",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestRenderExposesTheDocumentedSeries(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	checked := now.Add(-30 * time.Second)
	latency := int64(123)
	src := &countingSource{
		monitors: []model.Monitor{
			{ID: 1, Name: "api", Kind: model.KindHTTP, Enabled: true},
			{ID: 2, Name: "db", Kind: model.KindTCP, Enabled: false},
		},
		states: []model.MonitorState{
			{MonitorID: 1, ProbeID: model.LocalProbeID, Status: model.StatusUp, LastCheckAt: &checked, LastLatencyMs: &latency},
			{MonitorID: 2, ProbeID: model.LocalProbeID, Status: model.StatusDown},
			// Never checked: no series at all, the way the console shows nothing.
			{MonitorID: 3, ProbeID: model.LocalProbeID, Status: model.StatusPending},
		},
		uptime: []store.UptimePoint{
			{MonitorID: 1, ProbeID: model.LocalProbeID, Total: 1000, OK: 999},
		},
		incidents: 1,
	}

	body, err := Render(context.Background(), src, now)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	out := string(body)

	for _, want := range []string{
		"# HELP bangzi_monitor_up ",
		"# TYPE bangzi_monitor_up gauge",
		`bangzi_monitor_up{monitor="api",kind="http",probe="local"} 1`,
		`bangzi_monitor_up{monitor="db",kind="tcp",probe="local"} 0`,
		`bangzi_monitor_uptime_ratio_24h{monitor="api",probe="local"} 0.999`,
		`bangzi_monitor_last_check_timestamp_seconds{monitor="api",probe="local"} `,
		`bangzi_monitor_last_latency_seconds{monitor="api",probe="local"} 0.123`,
		"# TYPE bangzi_incidents_open gauge\nbangzi_incidents_open 1",
		`bangzi_monitors_total{enabled="true"} 1`,
		`bangzi_monitors_total{enabled="false"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, `monitor="3"`) || strings.Contains(out, "pending") {
		t.Error("a monitor that was never checked must not produce a series")
	}
}

// A name with a quote or a newline must not break the exposition format.
func TestRenderEscapesLabelValues(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	src := &countingSource{
		monitors: []model.Monitor{{ID: 1, Name: "prod \"api\"\nnightly", Kind: model.KindHTTP, Enabled: true}},
		states:   []model.MonitorState{{MonitorID: 1, ProbeID: model.LocalProbeID, Status: model.StatusUp}},
	}

	body, err := Render(context.Background(), src, now)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(string(body), `monitor="prod \"api\"\nnightly"`) {
		t.Errorf("label value was not escaped:\n%s", body)
	}
}

// A scrape must cost the same whether there are two monitors or two hundred.
func TestRenderCostDoesNotGrowWithMonitors(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	few := &countingSource{
		monitors: []model.Monitor{{ID: 1, Name: "a"}},
		states:   []model.MonitorState{{MonitorID: 1, Status: model.StatusUp}},
	}
	many := &countingSource{}
	for i := int64(1); i <= 200; i++ {
		many.monitors = append(many.monitors, model.Monitor{ID: i, Name: "m"})
		many.states = append(many.states, model.MonitorState{MonitorID: i, Status: model.StatusUp})
	}

	if _, err := Render(context.Background(), few, now); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if _, err := Render(context.Background(), many, now); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if few.calls != many.calls {
		t.Errorf("a scrape asked the store %d times for 1 monitor and %d times for 200", few.calls, many.calls)
	}
	if few.calls != 4 {
		t.Errorf("expected a fixed four queries, got %d", few.calls)
	}
}
