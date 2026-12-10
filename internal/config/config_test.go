package config

import (
	"strings"
	"testing"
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
