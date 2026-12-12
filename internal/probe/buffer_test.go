package probe

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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
func TestBufferCapDropsOldestAtCustomLimit(t *testing.T) {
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
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat seeded file: %v", err)
	}
	sizeAfterAdds := info.Size()
	for i := 0; i < 8; i++ {
		if err := b.Commit(1); err != nil {
			t.Fatalf("Commit(1) #%d: %v", i, err)
		}
	}
	if got := peekIDs(t, b, 10); !sameIDs(got, 8, 9) {
		t.Fatalf("pending after compaction = %v, want [8 9]", got)
	}
	// The offset-only behaviour (persisting the head) would pass the checks
	// above without ever compacting, so pin that a generation actually
	// rotated and the sidecar agrees with the live buffer about it.
	if b.gen < 1 {
		t.Fatalf("no compaction happened (gen = %d): the consumed prefix was never folded", b.gen)
	}
	head, err := os.ReadFile(b.headPath)
	if err != nil {
		t.Fatalf("read sidecar: %v", err)
	}
	var sidecarGen int
	var sidecarOffset int64
	if _, err := fmt.Sscanf(string(head), "%d %d", &sidecarGen, &sidecarOffset); err != nil || sidecarGen != b.gen {
		t.Fatalf("sidecar = %q (gen %d, err %v), want gen %d", head, sidecarGen, err, b.gen)
	}
	if info, err := os.Stat(b.genPath(b.gen)); err != nil || info.Size() >= sizeAfterAdds {
		t.Fatalf("compacted generation size = %v, %v; want smaller than the seeded %d", info, err, sizeAfterAdds)
	}

	// Appends on the same (already compacted) buffer land in the new
	// generation file, in order.
	addResults(t, b, 10, 12)
	if got := peekIDs(t, b, 10); !sameIDs(got, 8, 9, 10, 11) {
		t.Fatalf("pending after post-compaction appends = %v, want [8 9 10 11]", got)
	}

	reopened, err := openBuffer(path, maxBufferedResults, 256)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := peekIDs(t, reopened, 10); !sameIDs(got, 8, 9, 10, 11) {
		t.Fatalf("pending after restart = %v, want [8 9 10 11]", got)
	}

	// The reopened queue drains correctly on the new generation.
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

// A valid result whose line is longer than the scanner's read buffer must
// survive a restart intact: the loader has to stitch bufio fragments back
// together instead of truncating or splitting the line.
func TestBufferLongLineSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	long := strings.Repeat("x", 70_000) // > the 64 KiB bufio fragment size
	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if err := b.Add(Result{MonitorID: 42, OK: false, Message: long}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	batch := reopened.Peek(1)
	if len(batch) != 1 || batch[0].MonitorID != 42 || batch[0].Message != long {
		t.Fatalf("long line after restart: %d results, message %d bytes; want monitor 42 with %d bytes",
			len(batch), len(firstMessage(batch)), len(long))
	}
}

func firstMessage(batch []Result) string {
	if len(batch) == 0 {
		return ""
	}
	return batch[0].Message
}

// A single line past the scan limit is skipped (never indexed), and the
// valid line after it is still found.
func TestBufferOversizedScanLineSkippedAndNextLineFound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	seed := "{\"monitorId\":1,\"message\":\"" + strings.Repeat("y", (1<<20)+10) + "\"}\n" +
		"{\"monitorId\":2,\"ok\":true}\n"
	if err := os.WriteFile(path, []byte(seed), 0o640); err != nil {
		t.Fatalf("seed: %v", err)
	}

	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if got := peekIDs(t, b, 10); !sameIDs(got, 2) {
		t.Fatalf("pending = %v, want only [2] past the oversized line", got)
	}
}

// A valid final line with no terminating newline is a complete result; the
// next append must start after a separator instead of merging into it.
func TestBufferValidFinalLineWithoutNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	if err := os.WriteFile(path, []byte(`{"monitorId":7,"ok":true}`), 0o640); err != nil {
		t.Fatalf("seed: %v", err)
	}

	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if b.Len() != 1 {
		t.Fatalf("len = %d, want the unterminated valid line counted", b.Len())
	}
	addResults(t, b, 8, 9)

	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := peekIDs(t, reopened, 10); !sameIDs(got, 7, 8) {
		t.Fatalf("pending = %v, want [7 8]", got)
	}
}

// A sidecar pointing past the end of its file, or at a generation file that
// no longer exists, must fall back to the surviving file from offset zero
// rather than reporting an empty (or invented) backlog.
func TestBufferSidecarBeyondEOFAndMissingGeneration(t *testing.T) {
	seedTwo := func(t *testing.T) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "results.jsonl")
		seed := "{\"monitorId\":1,\"ok\":true}\n{\"monitorId\":2,\"ok\":false}\n"
		if err := os.WriteFile(path, []byte(seed), 0o640); err != nil {
			t.Fatalf("seed: %v", err)
		}
		return path
	}

	t.Run("offset past end", func(t *testing.T) {
		path := seedTwo(t)
		if err := os.WriteFile(path+".head", []byte("0 999999\n"), 0o640); err != nil {
			t.Fatalf("sidecar: %v", err)
		}
		b, err := OpenBuffer(path)
		if err != nil {
			t.Fatalf("OpenBuffer: %v", err)
		}
		if got := peekIDs(t, b, 10); !sameIDs(got, 1, 2) {
			t.Fatalf("pending = %v, want [1 2]", got)
		}
	})

	t.Run("missing generation", func(t *testing.T) {
		path := seedTwo(t)
		if err := os.WriteFile(path+".head", []byte("3 10\n"), 0o640); err != nil {
			t.Fatalf("sidecar: %v", err)
		}
		b, err := OpenBuffer(path)
		if err != nil {
			t.Fatalf("OpenBuffer: %v", err)
		}
		if got := peekIDs(t, b, 10); !sameIDs(got, 1, 2) {
			t.Fatalf("pending = %v, want [1 2] from generation 0", got)
		}
	})
}

// Generation files and temporaries that no sidecar points at are crash
// debris; opening the buffer cleans them up without touching the live file.
func TestBufferCleansUpOrphanGenerations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "results.jsonl")
	if err := os.WriteFile(path, []byte("{\"monitorId\":1,\"ok\":true}\n"), 0o640); err != nil {
		t.Fatalf("seed: %v", err)
	}
	orphans := []string{
		filepath.Join(dir, "results.2.jsonl"),
		filepath.Join(dir, "results.1.jsonl.tmp"),
		path + ".head.tmp",
	}
	for _, orphan := range orphans {
		if err := os.WriteFile(orphan, []byte("debris"), 0o640); err != nil {
			t.Fatalf("seed orphan %s: %v", orphan, err)
		}
	}

	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if b.Len() != 1 {
		t.Fatalf("len = %d, want the one live result", b.Len())
	}
	for _, orphan := range orphans {
		if _, err := os.Stat(orphan); !os.IsNotExist(err) {
			t.Fatalf("orphan %s still present (stat err = %v)", orphan, err)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("live generation file was removed: %v", err)
	}
}

func TestBufferCommitClamps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	addResults(t, b, 0, 3)
	if err := b.Commit(0); err != nil {
		t.Fatalf("Commit(0): %v", err)
	}
	if b.Len() != 3 {
		t.Fatalf("Commit(0) changed the backlog to %d", b.Len())
	}
	if err := b.Commit(99); err != nil {
		t.Fatalf("Commit(99): %v", err)
	}
	if b.Len() != 0 {
		t.Fatalf("Commit past the end left %d results", b.Len())
	}
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("drained file = %v, %v; want truncated to 0", info, err)
	}
}

// Concurrent producers with a peek/commit consumer (the Agent's shape:
// monitor goroutines appending while the flush loop drains) must lose and
// duplicate nothing. This is the test that earns its keep under -race.
func TestBufferConcurrentAddPeekCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	b, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}

	const producers = 4
	const perProducer = 250
	const total = producers * perProducer

	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func(base int64) {
			defer wg.Done()
			for i := 0; i < perProducer; i++ {
				_ = b.Add(Result{MonitorID: base + int64(i), OK: true})
			}
		}(int64(p * perProducer))
	}

	seen := make(map[int64]bool, total)
	deadline := time.Now().Add(30 * time.Second)
	for len(seen) < total {
		if time.Now().After(deadline) {
			t.Fatalf("drained %d of %d under concurrency", len(seen), total)
		}
		batch := b.Peek(50)
		if len(batch) == 0 {
			time.Sleep(time.Millisecond)
			continue
		}
		for _, r := range batch {
			if seen[r.MonitorID] {
				t.Fatalf("result %d committed twice", r.MonitorID)
			}
			seen[r.MonitorID] = true
		}
		if err := b.Commit(len(batch)); err != nil {
			t.Fatalf("Commit: %v", err)
		}
	}
	wg.Wait()
	if b.Len() != 0 {
		t.Fatalf("len = %d after draining %d unique results", b.Len(), total)
	}
}
