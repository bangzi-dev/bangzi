package worker

import (
	"os"
	"strings"
	"testing"
)

// The worker is the same executable as the same user, so whatever it inherits is
// one engine escape away from plugin code.

func TestEnvGrantsTheWorkerNothingButItsBudget(t *testing.T) {
	t.Setenv("TZ", "Asia/Shanghai")
	hostVars := []string{
		"BANGZI_SECRET_KEY", "BANGZI_SESSION_SECRET", "BANGZI_ADMIN_PASSWORD",
		"BANGZI_DATA_DIR", "DATABASE_URL", "AWS_SECRET_ACCESS_KEY", "PATH",
	}
	for _, name := range hostVars {
		t.Setenv(name, "hunter2")
	}

	got := strings.Join(Env(128), "\n")
	for _, name := range hostVars {
		if strings.Contains(got, name+"=") {
			t.Errorf("the worker inherits %s: %q", name, got)
		}
	}
	if !strings.Contains(got, MemoryLimitEnv+"=128") {
		t.Errorf("the worker lost its memory budget: %q", got)
	}
	if !strings.Contains(got, "TZ=Asia/Shanghai") {
		t.Errorf("the worker lost the zone its dates render in: %q", got)
	}
}

func TestEnvSkipsAnUnsetTimeZone(t *testing.T) {
	t.Setenv("TZ", "UTC")
	os.Unsetenv("TZ")

	if got := Env(256); len(got) != 1 || got[0] != MemoryLimitEnv+"=256" {
		t.Errorf("env = %v, want the budget alone", got)
	}
}
