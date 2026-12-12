// Package metrics renders the host's state in the Prometheus text exposition
// format. It is a read-only view over the same rows the console shows, so a
// scrape costs a fixed handful of queries rather than one per monitor.
package metrics

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// Source is the part of the store a scrape needs.
type Source interface {
	ListMonitors(ctx context.Context) ([]model.Monitor, error)
	ListMonitorStates(ctx context.Context) ([]model.MonitorState, error)
	UptimeSummary(ctx context.Context, from, to time.Time) ([]store.UptimePoint, error)
	CountOpenIncidents(ctx context.Context) (int64, error)
}

// contentType is the exposition format this package writes.
const contentType = "text/plain; version=0.0.4; charset=utf-8"

// ContentType is the value the handler sets on its responses.
func ContentType() string { return contentType }

type series struct {
	labels []label
	value  float64
}

type label struct {
	name  string
	value string
}

// Render builds the exposition body. Uptime covers the last 24 hours, the same
// window the console draws.
func Render(ctx context.Context, src Source, now time.Time) ([]byte, error) {
	monitors, err := src.ListMonitors(ctx)
	if err != nil {
		return nil, fmt.Errorf("metrics: list monitors: %w", err)
	}
	states, err := src.ListMonitorStates(ctx)
	if err != nil {
		return nil, fmt.Errorf("metrics: list states: %w", err)
	}
	points, err := src.UptimeSummary(ctx, now.Add(-24*time.Hour), now)
	if err != nil {
		return nil, fmt.Errorf("metrics: uptime summary: %w", err)
	}
	incidents, err := src.CountOpenIncidents(ctx)
	if err != nil {
		return nil, fmt.Errorf("metrics: open incidents: %w", err)
	}

	byID := make(map[int64]model.Monitor, len(monitors))
	enabled, disabled := 0, 0
	for _, m := range monitors {
		byID[m.ID] = m
		if m.Enabled {
			enabled++
		} else {
			disabled++
		}
	}

	up := make([]series, 0, len(states))
	lastCheck := make([]series, 0, len(states))
	lastLatency := make([]series, 0, len(states))
	for _, st := range states {
		monitor, ok := byID[st.MonitorID]
		if !ok {
			continue
		}
		// A monitor that has never been checked has no verdict to report; the
		// console shows it as pending rather than up.
		if st.Status == model.StatusUp || st.Status == model.StatusDown {
			value := 0.0
			if st.Status == model.StatusUp {
				value = 1
			}
			up = append(up, series{
				labels: monitorLabels(monitor, st.ProbeID),
				value:  value,
			})
		}
		if st.LastCheckAt != nil {
			lastCheck = append(lastCheck, series{
				labels: probeLabels(monitor, st.ProbeID),
				value:  float64(st.LastCheckAt.Unix()),
			})
		}
		if st.LastLatencyMs != nil {
			lastLatency = append(lastLatency, series{
				labels: probeLabels(monitor, st.ProbeID),
				value:  float64(*st.LastLatencyMs) / 1000,
			})
		}
	}

	uptime := make([]series, 0, len(points))
	for _, point := range points {
		monitor, ok := byID[point.MonitorID]
		if !ok || point.Total == 0 {
			continue
		}
		uptime = append(uptime, series{
			labels: probeLabels(monitor, point.ProbeID),
			value:  float64(point.OK) / float64(point.Total),
		})
	}

	var b strings.Builder
	writeFamily(&b, "bangzi_monitor_up",
		"Whether the monitor is up at one location: 1 up, 0 down. Absent until the first check.",
		"gauge", sortSeries(up))
	writeFamily(&b, "bangzi_monitor_uptime_ratio_24h",
		"Availability over the last 24 hours, from 0 to 1.", "gauge", sortSeries(uptime))
	writeFamily(&b, "bangzi_monitor_last_check_timestamp_seconds",
		"Unix time of the newest check at one location.", "gauge", sortSeries(lastCheck))
	writeFamily(&b, "bangzi_monitor_last_latency_seconds",
		"Latency of the newest check at one location.", "gauge", sortSeries(lastLatency))

	writeFamily(&b, "bangzi_incidents_open",
		"Incidents that have not been resolved.", "gauge",
		[]series{{value: float64(incidents)}})
	writeFamily(&b, "bangzi_monitors_total",
		"Monitors by whether they are enabled.", "gauge",
		[]series{
			{labels: []label{{name: "enabled", value: "true"}}, value: float64(enabled)},
			{labels: []label{{name: "enabled", value: "false"}}, value: float64(disabled)},
		})

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	writeFamily(&b, "bangzi_go_heap_alloc_bytes",
		"Bytes of Go heap holding live objects.", "gauge",
		[]series{{value: float64(mem.HeapAlloc)}})
	writeFamily(&b, "bangzi_go_heap_sys_bytes",
		"Bytes obtained from the OS for the heap, including idle spans.", "gauge",
		[]series{{value: float64(mem.HeapSys)}})
	writeFamily(&b, "bangzi_go_heap_idle_bytes",
		"Bytes in idle heap spans the runtime has not yet returned to the OS.", "gauge",
		[]series{{value: float64(mem.HeapIdle)}})
	return []byte(b.String()), nil
}

func monitorLabels(m model.Monitor, probe string) []label {
	return []label{
		{name: "monitor", value: m.Name},
		{name: "kind", value: string(m.Kind)},
		{name: "probe", value: probe},
	}
}

func probeLabels(m model.Monitor, probe string) []label {
	return []label{
		{name: "monitor", value: m.Name},
		{name: "probe", value: probe},
	}
}

// sortSeries keeps one scrape's output stable, so a diff in a graph is a change
// in the data rather than in the map iteration order.
func sortSeries(in []series) []series {
	key := func(s series) string {
		var b strings.Builder
		for _, l := range s.labels {
			b.WriteString(l.value)
			b.WriteByte(0)
		}
		return b.String()
	}
	sort.Slice(in, func(i, j int) bool { return key(in[i]) < key(in[j]) })
	return in
}

func writeFamily(b *strings.Builder, name, help, kind string, series []series) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	for _, s := range series {
		b.WriteString(name)
		if len(s.labels) > 0 {
			b.WriteByte('{')
			for i, l := range s.labels {
				if i > 0 {
					b.WriteByte(',')
				}
				fmt.Fprintf(b, `%s="%s"`, l.name, escapeLabel(l.value))
			}
			b.WriteByte('}')
		}
		b.WriteByte(' ')
		b.WriteString(strconv.FormatFloat(s.value, 'g', -1, 64))
		b.WriteByte('\n')
	}
}

// escapeLabel quotes a value the way the exposition format requires: a
// backslash, a double quote and a newline each need an escape.
func escapeLabel(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
