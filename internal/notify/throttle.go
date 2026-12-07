package notify

import (
	"sort"
	"sync"
	"time"
)

// Limiter enforces a per-channel delivery rate and holds back events that do
// not fit, coalescing them per monitor so a storm of state changes on one
// monitor collapses into a single later delivery.
type Limiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	sent    map[int64][]time.Time
	pending map[int64]map[int64]pendingEntry
	seq     int
}

type pendingEntry struct {
	job job
	seq int
}

// NewLimiter builds a limiter allowing limit deliveries per channel per window.
func NewLimiter(limit int, window time.Duration) *Limiter {
	if limit <= 0 {
		limit = 20
	}
	if window <= 0 {
		window = time.Minute
	}
	return &Limiter{
		limit:   limit,
		window:  window,
		sent:    make(map[int64][]time.Time),
		pending: make(map[int64]map[int64]pendingEntry),
	}
}

// Allow reports whether a delivery may proceed now, recording it if so.
func (l *Limiter) Allow(channelID int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	kept := l.sent[channelID][:0]
	cutoff := now.Add(-l.window)
	for _, ts := range l.sent[channelID] {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	l.sent[channelID] = kept

	if len(kept) >= l.limit {
		return false
	}
	l.sent[channelID] = append(kept, now)
	return true
}

// Defer parks a job until the channel has capacity again. A newer event for
// the same monitor replaces the older one.
func (l *Limiter) Defer(channelID int64, j job) {
	l.mu.Lock()
	defer l.mu.Unlock()

	byMonitor, ok := l.pending[channelID]
	if !ok {
		byMonitor = make(map[int64]pendingEntry)
		l.pending[channelID] = byMonitor
	}
	l.seq++
	byMonitor[j.event.Monitor.ID] = pendingEntry{job: j, seq: l.seq}
}

// TakeReady returns the parked jobs that now fit within the rate limit, in
// the order they were deferred.
func (l *Limiter) TakeReady(now time.Time) []job {
	l.mu.Lock()
	channelIDs := make([]int64, 0, len(l.pending))
	for id := range l.pending {
		channelIDs = append(channelIDs, id)
	}
	sort.Slice(channelIDs, func(i, j int) bool { return channelIDs[i] < channelIDs[j] })

	var ready []job
	for _, channelID := range channelIDs {
		entries := l.pending[channelID]
		ordered := make([]pendingEntry, 0, len(entries))
		for _, entry := range entries {
			ordered = append(ordered, entry)
		}
		sort.Slice(ordered, func(i, j int) bool { return ordered[i].seq < ordered[j].seq })

		for _, entry := range ordered {
			if !l.allowLocked(channelID, now) {
				break
			}
			ready = append(ready, entry.job)
			delete(entries, entry.job.event.Monitor.ID)
		}
		if len(entries) == 0 {
			delete(l.pending, channelID)
		}
	}
	l.mu.Unlock()
	return ready
}

// PendingCount reports how many events are currently parked for a channel.
func (l *Limiter) PendingCount(channelID int64) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.pending[channelID])
}

func (l *Limiter) allowLocked(channelID int64, now time.Time) bool {
	kept := l.sent[channelID][:0]
	cutoff := now.Add(-l.window)
	for _, ts := range l.sent[channelID] {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	l.sent[channelID] = kept
	if len(kept) >= l.limit {
		return false
	}
	l.sent[channelID] = append(kept, now)
	return true
}
