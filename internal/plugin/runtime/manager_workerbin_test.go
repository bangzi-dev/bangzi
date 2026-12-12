package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

// Worker resolution order: an explicit BANGZI_WORKER_BIN override wins,
// then a sibling bangzi-worker binary next to the running executable
// (the shipped layout), then the running executable itself (the legacy
// `plugin-worker` subcommand fallback for single-file deployments).
func TestWorkerBinPathResolution(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "bangzi")

	if got := workerBinPath(filepath.Join(dir, "custom-worker"), self); got != filepath.Join(dir, "custom-worker") {
		t.Fatalf("configured override lost: got %q", got)
	}

	sibling := filepath.Join(dir, workerBinaryName())
	if err := os.WriteFile(sibling, []byte("worker"), 0o755); err != nil {
		t.Fatalf("seed sibling: %v", err)
	}
	if got := workerBinPath("", self); got != sibling {
		t.Fatalf("sibling next to the executable not preferred: got %q, want %q", got, sibling)
	}

	if err := os.Remove(sibling); err != nil {
		t.Fatalf("remove sibling: %v", err)
	}
	if got := workerBinPath("", self); got != self {
		t.Fatalf("without a sibling the executable itself is the fallback: got %q, want %q", got, self)
	}
}
