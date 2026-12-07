package secrets

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func newResolver(t *testing.T) (*Resolver, *store.Store) {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })

	key := make([]byte, KeySize)
	for i := range key {
		key[i] = byte(i + 1)
	}
	cipher, err := NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	st := store.New(handle)
	return NewResolver(st, cipher), st
}

func seal(t *testing.T, r *Resolver, ownerType string, ownerID int64, key, value string) {
	t.Helper()
	sealed, err := r.cipher.Encrypt(value, AAD(ownerType, ownerID, key))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if err := r.store.ApplyConfigSecrets(context.Background(), ownerType, ownerID, map[string]string{key: sealed}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}
}

func TestResolverMergesMonitorSecrets(t *testing.T) {
	ctx := context.Background()
	r, st := newResolver(t)

	monitor := model.Monitor{
		ID:     7,
		Config: json.RawMessage(`{"database":0,"auth":{"user":"ops"}}`),
	}
	seal(t, r, store.SecretOwnerMonitor, monitor.ID, "password", "hunter2")
	seal(t, r, store.SecretOwnerMonitor, monitor.ID, "auth.pass", "s3cret")

	merged, err := r.Monitor(ctx, monitor)
	if err != nil {
		t.Fatalf("Monitor: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(merged, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc["password"] != "hunter2" {
		t.Fatalf("password = %v, want hunter2", doc["password"])
	}
	auth, _ := doc["auth"].(map[string]any)
	if auth["user"] != "ops" || auth["pass"] != "s3cret" {
		t.Fatalf("auth = %v", auth)
	}
	if doc["database"] != float64(0) {
		t.Fatalf("public config lost: %v", doc)
	}
	_ = st
}

func TestResolverReturnsStoredConfigWhenNoSecrets(t *testing.T) {
	ctx := context.Background()
	r, _ := newResolver(t)

	monitor := model.Monitor{ID: 1, Config: json.RawMessage(`{"database":0}`)}
	merged, err := r.Monitor(ctx, monitor)
	if err != nil {
		t.Fatalf("Monitor: %v", err)
	}
	if string(merged) != `{"database":0}` {
		t.Fatalf("merged = %s", merged)
	}
}

func TestResolverFailsWhenTheKeyChanged(t *testing.T) {
	ctx := context.Background()
	r, st := newResolver(t)

	sealed, err := r.cipher.Encrypt("hunter2", AAD(store.SecretOwnerChannel, 3, "accessToken"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if err := st.ApplyConfigSecrets(ctx, store.SecretOwnerChannel, 3, map[string]string{"accessToken": sealed}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}

	other, err := NewCipher(make([]byte, KeySize))
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	broken := NewResolver(st, other)
	if _, err := broken.Channel(ctx, model.NotificationChannel{ID: 3, Config: json.RawMessage(`{}`)}); err == nil {
		t.Fatal("Channel with a different key: expected an error")
	}
}
