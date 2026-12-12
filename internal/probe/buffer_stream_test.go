package probe

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func seedResultsFile(t *testing.T, path string, n int) {
	t.Helper()
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "{\"monitorId\":%d,\"ok\":true,\"message\":\"m%d\"}\n", i, i)
	}
	if err := writeFile(path, b.String()); err != nil {
		t.Fatalf("seed file: %v", err)
	}
}

// A large pre-existing backlog is counted and paged through without the
// buffer ever needing to materialise it: Len is exact, Peek returns the
// oldest results first and does not consume, Commit drops from the front
// durably.
func TestBufferStreamsLargeBacklog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	seedResultsFile(t, path, 5000)

	buffer, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if buffer.Len() != 5000 {
		t.Fatalf("Len = %d, want 5000", buffer.Len())
	}

	head := buffer.Peek(3)
	if len(head) != 3 || head[0].MonitorID != 0 || head[2].MonitorID != 2 {
		t.Fatalf("Peek(3) = %+v", head)
	}
	if buffer.Len() != 5000 {
		t.Fatalf("Peek consumed entries: Len = %d", buffer.Len())
	}

	if err := buffer.Commit(4998); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if buffer.Len() != 2 {
		t.Fatalf("Len after commit = %d, want 2", buffer.Len())
	}
	tail := buffer.Peek(10)
	if len(tail) != 2 || tail[0].MonitorID != 4998 || tail[1].MonitorID != 4999 {
		t.Fatalf("tail = %+v", tail)
	}

	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Len() != 2 || reopened.Peek(1)[0].MonitorID != 4998 {
		t.Fatalf("commit not durable across reopen: Len=%d", reopened.Len())
	}
}

// Committing past a corrupt line drops the corrupt line instead of
// preserving it forever.
func TestBufferCommitDropsCorruptLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	if err := writeFile(path, "{\"monitorId\":1,\"ok\":true}\nnot json\n{\"monitorId\":2,\"ok\":false}\n"); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	buffer, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if err := buffer.Commit(1); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if buffer.Len() != 1 {
		t.Fatalf("Len after commit = %d, want 1", buffer.Len())
	}
	if got := buffer.Peek(10); len(got) != 1 || got[0].MonitorID != 2 {
		t.Fatalf("remaining = %+v, want only monitor 2", got)
	}

	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Len() != 1 {
		t.Fatalf("corrupt line survived the rewrite: Len = %d", reopened.Len())
	}
}

// Appending to a buffer whose file still contains a corrupt line keeps
// the valid prefix and the new result, in order.
func TestBufferAddSkipsCorruptSeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	if err := writeFile(path, "garbage\n{\"monitorId\":7,\"ok\":true}\n"); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	buffer, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if err := buffer.Add(Result{MonitorID: 8, OK: false}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	got := buffer.Peek(10)
	if len(got) != 2 || got[0].MonitorID != 7 || got[1].MonitorID != 8 {
		t.Fatalf("Peek = %+v, want monitors 7 then 8", got)
	}
}

func TestBufferEmptyBacklog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")

	buffer, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if buffer.Len() != 0 {
		t.Fatalf("Len = %d, want 0", buffer.Len())
	}
	if got := buffer.Peek(10); len(got) != 0 {
		t.Fatalf("Peek on empty = %+v", got)
	}
	if got := buffer.Peek(0); len(got) != 0 {
		t.Fatalf("Peek(0) = %+v", got)
	}
	if err := buffer.Commit(5); err != nil {
		t.Fatalf("Commit on empty: %v", err)
	}
	if err := buffer.Commit(0); err != nil {
		t.Fatalf("Commit(0): %v", err)
	}
	if err := buffer.Add(Result{MonitorID: 1, OK: true}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if buffer.Len() != 1 || buffer.Peek(1)[0].MonitorID != 1 {
		t.Fatalf("after Add: Len=%d", buffer.Len())
	}
}

// The cap drops the oldest results first, durably, in the file as well
// as in Len/Peek.
func TestBufferCapDropsOldest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")

	buffer, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	buffer.maxResults = 3
	for i := 0; i < 5; i++ {
		if err := buffer.Add(Result{MonitorID: int64(i), OK: true}); err != nil {
			t.Fatalf("Add %d: %v", i, err)
		}
	}

	if buffer.Len() != 3 {
		t.Fatalf("Len = %d, want the cap of 3", buffer.Len())
	}
	got := buffer.Peek(10)
	if len(got) != 3 || got[0].MonitorID != 2 || got[2].MonitorID != 4 {
		t.Fatalf("Peek after cap = %+v, want monitors 2,3,4", got)
	}

	reopened, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Len() != 3 || reopened.Peek(1)[0].MonitorID != 2 {
		t.Fatalf("cap not durable: Len=%d", reopened.Len())
	}
}
