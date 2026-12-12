package main

import (
	"slices"
	"testing"
)

func TestParseCommand(t *testing.T) {
	cases := []struct {
		name string
		args []string
		cmd  string
		rest []string
	}{
		{name: "no arguments", args: nil, cmd: "run", rest: nil},
		{name: "explicit run", args: []string{"run", "--server", "http://x"}, cmd: "run", rest: []string{"--server", "http://x"}},
		{name: "flags without run (the documented form)", args: []string{"--server", "http://x", "--token", "t"}, cmd: "run", rest: []string{"--server", "http://x", "--token", "t"}},
		{name: "version", args: []string{"version"}, cmd: "version", rest: nil},
		{name: "plugin-worker", args: []string{"plugin-worker"}, cmd: "plugin-worker", rest: nil},
		{name: "unknown bare word stays a command", args: []string{"bogus"}, cmd: "bogus", rest: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, rest := parseCommand(tc.args)
			if cmd != tc.cmd || !slices.Equal(rest, tc.rest) {
				t.Fatalf("parseCommand(%v) = (%q, %v), want (%q, %v)", tc.args, cmd, rest, tc.cmd, tc.rest)
			}
		})
	}
}

func TestEnvInts(t *testing.T) {
	t.Run("positive accepts", func(t *testing.T) {
		t.Setenv("BANGZI_WORKER_MEMORY_MB", "64")
		if got := envPositiveInt("BANGZI_WORKER_MEMORY_MB", 256); got != 64 {
			t.Fatalf("got %d, want 64", got)
		}
	})
	t.Run("positive rejects zero negative garbage unset", func(t *testing.T) {
		for _, value := range []string{"0", "-3", "lots", ""} {
			t.Setenv("BANGZI_WORKER_MEMORY_MB", value)
			if got := envPositiveInt("BANGZI_WORKER_MEMORY_MB", 256); got != 256 {
				t.Fatalf("value %q: got %d, want fallback 256", value, got)
			}
		}
	})
	t.Run("signed accepts negative for disable", func(t *testing.T) {
		t.Setenv("BANGZI_WORKER_IDLE_TTL_SECONDS", "-1")
		if got := envInt("BANGZI_WORKER_IDLE_TTL_SECONDS", 0); got != -1 {
			t.Fatalf("got %d, want -1", got)
		}
		t.Setenv("BANGZI_WORKER_IDLE_TTL_SECONDS", "garbage")
		if got := envInt("BANGZI_WORKER_IDLE_TTL_SECONDS", 7); got != 7 {
			t.Fatalf("garbage: got %d, want fallback 7", got)
		}
	})
}
