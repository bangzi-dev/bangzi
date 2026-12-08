package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func checkManifest(id string, timeoutMs int, configSchema string) string {
	return fmt.Sprintf(`{
  "id": %q,
  "name": "Test Check",
  "version": "1.0.0",
  "hostApiVersion": "^1.0.0",
  "kind": "check",
  "entry": "index.js",
  "permissions": {"network": []},
  "configSchema": %s,
  "timeoutMs": %d
}`, id, configSchema, timeoutMs)
}

// Two monitors that use the same plugin run concurrently, so the host must
// keep their calls apart instead of letting them share one worker stream.

func TestConcurrentCallsOnOnePluginAreSerialized(t *testing.T) {
	f := newFixture(t)
	f.install(t, "slow-check", model.PluginCheck, checkManifest("slow-check", 10000, `{"type": "object"}`), `
module.exports = {
  check: function (ctx) {
    host.sleep(200);
    var seen = host.kv.get("calls");
    host.kv.set("calls", String((seen === "" ? 0 : parseInt(seen, 10)) + 1));
    return { ok: true, latencyMs: 1, message: "done" };
  }
};`)

	const callers = 2
	errs := make([]error, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			_, errs[index] = f.m.Check(context.Background(), "slow-check", "127.0.0.1:9", json.RawMessage(`{}`))
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("call %d failed: %v", i, err)
		}
	}
	calls, err := f.st.KVGet(context.Background(), "slow-check", "calls")
	if err != nil {
		t.Fatalf("KVGet: %v", err)
	}
	if calls != "2" {
		t.Fatalf("the plugin ran %q times, want 2", calls)
	}
}

// An operator who mistypes a token must be told what is wrong without the
// plugin being disabled for it.

func TestTruncateKeepsRunesIntact(t *testing.T) {
	cases := []struct {
		in   string
		max  int
		want string
	}{
		{"short", 10, "short"},
		{"éé", 3, "é"},
		{"日本語", 4, "日"},
		{"日本語", 9, "日本語"},
		{"abc", 0, ""},
	}
	for _, tc := range cases {
		got := truncate(tc.in, tc.max)
		if got != tc.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", tc.in, tc.max, got, tc.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("truncate(%q, %d) produced invalid UTF-8", tc.in, tc.max)
		}
	}
}
