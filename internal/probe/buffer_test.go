package probe

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func addResults(t *testing.T, b *Buffer, from, to int64) {
	t.Helper()
	for id := from; id < to; id++ {
		if err := b.Add(Result{
			MonitorID: id,
			OK:        false,
			Message:   fmt.Sprintf("monitor %d connection refused", id),
		}); err != nil {
			t.Fatalf("Add(%d): %v", id, err)
		}
	}
}

func peekIDs(t *testing.T, b *Buffer, max int) []int64 {
	t.Helper()
	batch := b.Peek(max)
	ids := make([]int64, 0, len(batch))
	for _, r := range batch {
		ids = append(ids, r.MonitorID)
	}
	return ids
}

func sameIDs(got []int64, want ...int64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// A partial commit must be durable without rewriting the file: the head
// offset in the sidecar is what a restart honours. This is the property the
// old rewrite-on-commit buffer had, kept now through the offset.
func TestBufferPartialCommitSurvivesRestartWithoutRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	addResults(t, b, 0, 4)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	sizeBefore := info.Size()

	if err := b.Commit(2); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatalf("stat after commit: %v", err)
	}
	if info.Size() != sizeBefore {
		t.Fatalf("a partial commit rewrote the file: size %d -> %d, want %d", info.Size(), sizeBefore, sizeBefore)
	}

	// Appends after the commit land after the pending lines, and a restart
	// still sees exactly the uncommitted tail in order.
	addResults(t, b, 4, 5)
	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := peekIDs(t, reopened, 10); !sameIDs(got, 2, 3, 4) {
		t.Fatalf("after restart pending = %v, want [2 3 4]", got)
	}
}

// Draining the queue truncates the generation file in place, and the same
// buffer keeps working from offset zero afterwards.
func TestBufferDrainTruncatesAndBufferStaysUsable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	addResults(t, b, 0, 3)
	if err := b.Commit(3); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("drained file size = %v, %v; want 0", info, err)
	}

	addResults(t, b, 3, 5)
	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := peekIDs(t, reopened, 10); !sameIDs(got, 3, 4) {
		t.Fatalf("pending = %v, want [3 4]", got)
	}
}

// Over the cap the oldest results are dropped, on the live buffer and after
// a restart (the open-time trim re-applies the same limit).
func TestBufferCapDropsOldest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	b, err := openBuffer(path, 3, defaultCompactMinBytes)
	if err != nil {
		t.Fatalf("openBuffer: %v", err)
	}
	addResults(t, b, 0, 6)
	if b.Len() != 3 {
		t.Fatalf("len = %d, want the cap of 3", b.Len())
	}
	if got := peekIDs(t, b, 10); !sameIDs(got, 3, 4, 5) {
		t.Fatalf("pending = %v, want [3 4 5]", got)
	}

	reopened, err := openBuffer(path, 3, defaultCompactMinBytes)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := peekIDs(t, reopened, 10); !sameIDs(got, 3, 4, 5) {
		t.Fatalf("after restart pending = %v, want [3 4 5]", got)
	}
}

// Compaction folds the consumed prefix into a new generation file once the
// dead prefix is at least the configured size and half the file. The pending
// lines and the sidecar must agree afterwards, on disk and after a restart.
func TestBufferCompactionKeepsPendingLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	// A tiny threshold so the test does not need megabytes of results: each
	// seeded line is a little over 100 bytes.
	b, err := openBuffer(path, maxBufferedResults, 256)
	if err != nil {
		t.Fatalf("openBuffer: %v", err)
	}
	addResults(t, b, 0, 10)
	for i := 0; i < 8; i++ {
		if err := b.Commit(1); err != nil {
			t.Fatalf("Commit(1) #%d: %v", i, err)
		}
	}
	if got := peekIDs(t, b, 10); !sameIDs(got, 8, 9) {
		t.Fatalf("pending after compaction = %v, want [8 9]", got)
	}

	reopened, err := openBuffer(path, maxBufferedResults, 256)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := peekIDs(t, reopened, 10); !sameIDs(got, 8, 9) {
		t.Fatalf("pending after restart = %v, want [8 9]", got)
	}

	// The queue must still accept and drain correctly on the new generation.
	addResults(t, reopened, 10, 12)
	if err := reopened.Commit(4); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if reopened.Len() != 0 {
		t.Fatalf("len after drain = %d, want 0", reopened.Len())
	}
}

// A torn final line (writer died mid-append) is dropped, and the next append
// starts on its own line instead of merging into the fragment.
func TestBufferTornFinalLineDroppedAndAppendStillWorks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	seed := "{\"monitorId\":1,\"ok\":true}\n{\"monitorId\":9,\"ok\":fals"
	if err := os.WriteFile(path, []byte(seed), 0o640); err != nil {
		t.Fatalf("seed: %v", err)
	}

	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if b.Len() != 1 {
		t.Fatalf("len = %d, want only the intact line", b.Len())
	}
	addResults(t, b, 2, 3)

	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := peekIDs(t, reopened, 10); !sameIDs(got, 1, 2) {
		t.Fatalf("pending = %v, want [1 2]", got)
	}
}

// A large backlog drains in batches, oldest first, with nothing lost or
// reordered — the shape Agent.flush drives.
func TestBufferDrainsLargeBacklogInOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	const total = 5000
	addResults(t, b, 0, total)

	var seen int64
	for b.Len() > 0 {
		batch := b.Peek(500)
		for _, r := range batch {
			if r.MonitorID != seen {
				t.Fatalf("out of order at %d: got monitor %d", seen, r.MonitorID)
			}
			seen++
		}
		if err := b.Commit(len(batch)); err != nil {
			t.Fatalf("Commit: %v", err)
		}
	}
	if seen != total {
		t.Fatalf("drained %d of %d results", seen, total)
	}
}

// The on-disk sidecar is the durability contract for commits; a garbage
// sidecar must not lose the backlog.
func TestBufferIgnoresGarbageSidecar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	addResults(t, b, 0, 2)
	if err := os.WriteFile(path+".head", []byte("not a head offset"), 0o640); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}

	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := peekIDs(t, reopened, 10); !sameIDs(got, 0, 1) {
		t.Fatalf("pending = %v, want [0 1]", got)
	}
	if !strings.Contains(fmt.Sprint(reopened.Len()), "2") {
		t.Fatalf("len = %d", reopened.Len())
	}
}
