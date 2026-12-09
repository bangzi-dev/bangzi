package model

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	// The timezone database is embedded so a recurring window resolves on a
	// container that ships no tzdata of its own.
	_ "time/tzdata"
)

// Announcement styles, from calm to alarming.
const (
	AnnouncementInfo    = "info"
	AnnouncementWarning = "warning"
	AnnouncementDanger  = "danger"
	AnnouncementSuccess = "success"
)

// PageAnnouncement is an incident an operator writes on a page, as opposed to
// the ones a failing check opens by itself.
type PageAnnouncement struct {
	ID           int64
	StatusPageID int64
	Title        string
	Content      string
	Style        string
	Pinned       bool
	Active       bool
	StartedAt    time.Time
	EndedAt      *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Maintenance strategies.
const (
	// MaintenanceManual runs until the operator turns it off.
	MaintenanceManual = "manual"
	// MaintenanceSingle runs between two instants.
	MaintenanceSingle = "single"
	// MaintenanceRecurring repeats inside a window of the day.
	MaintenanceRecurring = "recurring"
)

// Recurrence patterns of a recurring maintenance.
const (
	RecurrenceDaily   = "daily"
	RecurrenceWeekly  = "weekly"
	RecurrenceMonthly = "monthly"
)

// Maintenance is a planned window during which a failure is expected.
type Maintenance struct {
	ID          int64
	Title       string
	Description string
	Strategy    string
	Active      bool
	// StartAt and EndAt bound the window: the instants of a single one, or the
	// dates a recurring one may run between. Zero means unbounded.
	StartAt     time.Time
	EndAt       time.Time
	Timezone    string
	Recurrence  string
	Weekdays    []int
	DayOfMonth  int
	WindowStart string
	WindowEnd   string
	CreatedAt   time.Time
	UpdatedAt   time.Time

	MonitorIDs    []int64
	StatusPageIDs []int64
}

// Covers reports whether the maintenance is running at an instant.
func (m Maintenance) Covers(at time.Time) bool {
	if !m.Active {
		return false
	}
	switch m.Strategy {
	case MaintenanceManual:
		return true
	case MaintenanceSingle:
		return !at.Before(m.StartAt) && at.Before(m.EndAt)
	case MaintenanceRecurring:
		return m.coversRecurring(at)
	default:
		return false
	}
}

func (m Maintenance) coversRecurring(at time.Time) bool {
	location, err := Location(m.Timezone)
	if err != nil {
		location = time.UTC
	}
	local := at.In(location)

	if !m.StartAt.IsZero() && local.Before(m.StartAt.In(location)) {
		return false
	}
	if !m.EndAt.IsZero() && !local.Before(m.EndAt.In(location)) {
		return false
	}

	switch m.Recurrence {
	case RecurrenceDaily:
	case RecurrenceWeekly:
		if !slices.Contains(m.Weekdays, int(local.Weekday())) {
			return false
		}
	case RecurrenceMonthly:
		if local.Day() != m.DayOfMonth {
			return false
		}
	default:
		return false
	}

	start, startOK := parseMinutes(m.WindowStart)
	end, endOK := parseMinutes(m.WindowEnd)
	if !startOK || !endOK {
		return false
	}
	minutes := local.Hour()*60 + local.Minute()
	if start <= end {
		return minutes >= start && minutes < end
	}
	// A window that ends before it starts runs through midnight.
	return minutes >= start || minutes < end
}

// parseMinutes reads an "HH:MM" clock time as minutes since midnight.
func parseMinutes(value string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, false
	}
	hours, err := strconv.Atoi(parts[0])
	if err != nil || hours < 0 || hours > 23 {
		return 0, false
	}
	minutes, err := strconv.Atoi(parts[1])
	if err != nil || minutes < 0 || minutes > 59 {
		return 0, false
	}
	return hours*60 + minutes, true
}

// ValidTimezone reports whether a timezone name can be resolved.
func ValidTimezone(name string) bool {
	if name == "" {
		return false
	}
	_, err := Location(name)
	return err == nil
}

// locationCache remembers resolved timezones. LoadLocation parses the zone
// database on every call, and one status page render or maintenance window
// resolves the same name repeatedly.
var locationCache sync.Map // name -> cachedLocation

type cachedLocation struct {
	location *time.Location
	err      error
}

// Location resolves a timezone name, remembering the outcome. A name that
// cannot be resolved is cached too: tzdata is embedded, so the answer cannot
// change while the process runs.
func Location(name string) (*time.Location, error) {
	if cached, ok := locationCache.Load(name); ok {
		entry := cached.(cachedLocation)
		return entry.location, entry.err
	}
	location, err := time.LoadLocation(name)
	locationCache.Store(name, cachedLocation{location: location, err: err})
	return location, err
}
