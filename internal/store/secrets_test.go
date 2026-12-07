package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func TestConfigSecretLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	if err := s.ApplyConfigSecrets(ctx, SecretOwnerMonitor, 7, map[string]string{"password": "c1", "auth.pass": "c2"}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}
	secrets, err := s.ListConfigSecrets(ctx, SecretOwnerMonitor, 7)
	if err != nil {
		t.Fatalf("ListConfigSecrets: %v", err)
	}
	if len(secrets) != 2 || secrets[0].Key != "auth.pass" || secrets[0].Ciphertext != "c2" {
		t.Fatalf("secrets = %+v, want auth.pass then password", secrets)
	}

	// An upsert replaces the value and a clear removes only the named path.
	if err := s.ApplyConfigSecrets(ctx, SecretOwnerMonitor, 7, map[string]string{"password": "c3"}, []string{"auth.pass"}); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}
	keys, err := s.ListConfigSecretKeys(ctx, SecretOwnerMonitor, 7)
	if err != nil {
		t.Fatalf("ListConfigSecretKeys: %v", err)
	}
	if len(keys) != 1 || keys[0] != "password" {
		t.Fatalf("keys = %v, want [password]", keys)
	}
	secrets, err = s.ListConfigSecrets(ctx, SecretOwnerMonitor, 7)
	if err != nil {
		t.Fatalf("ListConfigSecrets: %v", err)
	}
	if secrets[0].Ciphertext != "c3" {
		t.Fatalf("ciphertext = %q, want c3", secrets[0].Ciphertext)
	}
}

func TestConfigSecretsAreScopedToTheOwner(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	if err := s.ApplyConfigSecrets(ctx, SecretOwnerMonitor, 1, map[string]string{"password": "monitor"}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}
	if err := s.ApplyConfigSecrets(ctx, SecretOwnerChannel, 1, map[string]string{"password": "channel"}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}

	monitor, err := s.ListConfigSecrets(ctx, SecretOwnerMonitor, 1)
	if err != nil {
		t.Fatalf("ListConfigSecrets: %v", err)
	}
	if len(monitor) != 1 || monitor[0].Ciphertext != "monitor" {
		t.Fatalf("monitor secrets = %+v", monitor)
	}
	other, err := s.ListConfigSecrets(ctx, SecretOwnerMonitor, 2)
	if err != nil {
		t.Fatalf("ListConfigSecrets: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("secrets of another owner leaked: %+v", other)
	}
}

func TestDeletingAnOwnerRemovesItsSecrets(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	monitorID, err := s.CreateMonitor(ctx, model.Monitor{
		Name:        "redis",
		Kind:        model.KindPlugin,
		PluginID:    "check-redis",
		Target:      "127.0.0.1:6379",
		Config:      json.RawMessage(`{}`),
		IntervalSec: 60,
		TimeoutSec:  10,
		ProbeIDs:    []string{model.LocalProbeID},
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	channelID, err := s.CreateChannel(ctx, model.NotificationChannel{
		Name:     "dingtalk",
		Type:     model.ChannelPlugin,
		PluginID: "dingtalk",
		Config:   json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}

	if err := s.ApplyConfigSecrets(ctx, SecretOwnerMonitor, monitorID, map[string]string{"password": "c"}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}
	if err := s.ApplyConfigSecrets(ctx, SecretOwnerChannel, channelID, map[string]string{"accessToken": "c"}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}

	if err := s.DeleteMonitor(ctx, monitorID); err != nil {
		t.Fatalf("DeleteMonitor: %v", err)
	}
	if keys, err := s.ListConfigSecretKeys(ctx, SecretOwnerMonitor, monitorID); err != nil || len(keys) != 0 {
		t.Fatalf("monitor secrets survived the delete: %v (%v)", keys, err)
	}
	if keys, err := s.ListConfigSecretKeys(ctx, SecretOwnerChannel, channelID); err != nil || len(keys) != 1 {
		t.Fatalf("channel secrets were removed by a monitor delete: %v (%v)", keys, err)
	}

	if err := s.DeleteChannel(ctx, channelID); err != nil {
		t.Fatalf("DeleteChannel: %v", err)
	}
	if keys, err := s.ListConfigSecretKeys(ctx, SecretOwnerChannel, channelID); err != nil || len(keys) != 0 {
		t.Fatalf("channel secrets survived the delete: %v (%v)", keys, err)
	}
}
