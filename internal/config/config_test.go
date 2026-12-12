package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoopbackListener(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:8080", true},
		{"localhost:8080", true},
		{"[::1]:8080", true},
		{":8080", false},
		{"0.0.0.0:8080", false},
		{"10.0.0.5:8080", false},
		{"bangzi.example.com:8080", false},
		{"8080", false},
	}
	for _, tc := range cases {
		if got := (Config{HTTPAddr: tc.addr}).LoopbackListener(); got != tc.want {
			t.Errorf("LoopbackListener(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

// The development login must stay off anything reachable from beyond the
// local network, so a wildcard or public listener has to be refused rather
// than warned about.
func TestLoadRefusesDevAuthOnAPublicListener(t *testing.T) {
	cases := map[string]map[string]string{
		"password":  {"BANGZI_HTTP_ADDR": "0.0.0.0:8080", "BANGZI_DEV_PASSWORD": "development-only"},
		"autologin": {"BANGZI_HTTP_ADDR": ":8080", "BANGZI_DEV_AUTOLOGIN": "true"},
	}
	for name, envs := range cases {
		t.Run(name, func(t *testing.T) {
			for k, v := range envs {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil {
				t.Fatal("Load accepted the development login on a public listener")
			}
			if !strings.Contains(err.Error(), "loopback") || !strings.Contains(err.Error(), "private-LAN") {
				t.Fatalf("error = %q, want it to name the loopback/private-LAN requirement", err)
			}
		})
	}
}

func TestDevAuthListenerOK(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:8080", true},
		{"localhost:8080", true},
		{"[::1]:8080", true},
		{"192.168.1.10:8080", true},
		{"10.0.0.5:8080", true},
		{"172.16.0.5:8080", true},
		{"[fd00::1]:8080", true},
		{":8080", false},
		{"0.0.0.0:8080", false},
		{"[::]:8080", false},
		{"8.8.8.8:8080", false},
		{"bangzi.example.com:8080", false},
		{"8080", false},
	}
	for _, tc := range cases {
		if got := (Config{HTTPAddr: tc.addr}).DevAuthListenerOK(); got != tc.want {
			t.Errorf("DevAuthListenerOK(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

// clearDevAuth keeps a value the developer exported in their shell from reaching
// Load, which would otherwise decide these tests on its own.
func clearDevAuth(t *testing.T) {
	t.Helper()
	t.Setenv("BANGZI_DEV_PASSWORD", "")
	t.Setenv("BANGZI_DEV_AUTOLOGIN", "")
	t.Setenv("BANGZI_DEV_USER", "")
}

func TestLoadAcceptsDevAuthOnLoopback(t *testing.T) {
	clearDevAuth(t)
	t.Setenv("BANGZI_HTTP_ADDR", "127.0.0.1:18080")
	t.Setenv("BANGZI_DEV_PASSWORD", "development-only")
	t.Setenv("BANGZI_DEV_AUTOLOGIN", "1")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.DevPassword != "development-only" || !c.DevAutologin {
		t.Fatalf("dev settings = %q / %v", c.DevPassword, c.DevAutologin)
	}
	if c.DevUser != "admin" {
		t.Fatalf("DevUser = %q, want the documented default", c.DevUser)
	}
	if !c.DevAuthEnabled() {
		t.Fatal("DevAuthEnabled = false with the flags set")
	}
}

func TestLoadAcceptsDevAuthOnPrivateListener(t *testing.T) {
	clearDevAuth(t)
	t.Setenv("BANGZI_HTTP_ADDR", "192.168.1.10:18080")
	t.Setenv("BANGZI_DEV_PASSWORD", "development-only")
	t.Setenv("BANGZI_DEV_AUTOLOGIN", "1")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !c.DevAuthEnabled() {
		t.Fatal("DevAuthEnabled = false with the flags set")
	}
}

func TestLoadRejectsAShortDevPassword(t *testing.T) {
	clearDevAuth(t)
	t.Setenv("BANGZI_HTTP_ADDR", "127.0.0.1:8080")
	t.Setenv("BANGZI_DEV_PASSWORD", "abc")

	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a dev password the UI would refuse")
	}
}

func TestDevAuthIsOffByDefault(t *testing.T) {
	clearDevAuth(t)
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.DevAuthEnabled() {
		t.Fatalf("dev login is on by default: %+v", c)
	}
}

func TestLoadMemorySettings(t *testing.T) {
	clearDevAuth(t)
	clearMemorySettings(t)

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.MemoryLimitMB != DefaultMemoryLimitMB {
		t.Fatalf("MemoryLimitMB = %d, want the documented default %d", c.MemoryLimitMB, DefaultMemoryLimitMB)
	}
	if c.WorkerIdleTimeout != DefaultWorkerIdleTimeout {
		t.Fatalf("WorkerIdleTimeout = %v, want the documented default %v", c.WorkerIdleTimeout, DefaultWorkerIdleTimeout)
	}

	t.Setenv("BANGZI_MEMORY_LIMIT_MB", "64")
	t.Setenv("BANGZI_WORKER_IDLE_TIMEOUT", "90s")
	c, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.MemoryLimitMB != 64 {
		t.Fatalf("MemoryLimitMB = %d, want 64", c.MemoryLimitMB)
	}
	if c.WorkerIdleTimeout != 90*time.Second {
		t.Fatalf("WorkerIdleTimeout = %v, want 90s", c.WorkerIdleTimeout)
	}

	// Zero is meaningful for both settings: no soft limit, workers kept forever.
	t.Setenv("BANGZI_MEMORY_LIMIT_MB", "0")
	t.Setenv("BANGZI_WORKER_IDLE_TIMEOUT", "0s")
	c, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.MemoryLimitMB != 0 || c.WorkerIdleTimeout != 0 {
		t.Fatalf("zero settings = %d / %v, want both zero", c.MemoryLimitMB, c.WorkerIdleTimeout)
	}
}

func TestLoadRejectsInvalidMemorySettings(t *testing.T) {
	clearDevAuth(t)
	clearMemorySettings(t)

	t.Setenv("BANGZI_MEMORY_LIMIT_MB", "lots")
	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a non-numeric BANGZI_MEMORY_LIMIT_MB")
	}
	t.Setenv("BANGZI_MEMORY_LIMIT_MB", "-1")
	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a negative BANGZI_MEMORY_LIMIT_MB")
	}

	t.Setenv("BANGZI_MEMORY_LIMIT_MB", "32")
	t.Setenv("BANGZI_WORKER_IDLE_TIMEOUT", "eventually")
	if _, err := Load(); err == nil {
		t.Fatal("Load accepted an unparsable BANGZI_WORKER_IDLE_TIMEOUT")
	}
}

// clearMemorySettings keeps values exported in the developer's shell from
// deciding these tests.
func clearMemorySettings(t *testing.T) {
	t.Helper()
	t.Setenv("BANGZI_MEMORY_LIMIT_MB", "")
	t.Setenv("BANGZI_WORKER_IDLE_TIMEOUT", "")
}
