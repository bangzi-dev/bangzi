package secrets

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

const migrateSchema = `{
	"type": "object",
	"properties": {
		"host": {"type": "string"},
		"password": {"type": "string", "format": "password"},
		"auth": {"type": "object", "properties": {"pass": {"type": "string", "writeOnly": true}}}
	}
}`

type fakeSchemas map[string]json.RawMessage

func (f fakeSchemas) ConfigSchema(_ context.Context, pluginID string) (json.RawMessage, error) {
	schema, ok := f[pluginID]
	if !ok {
		return nil, errUnknownPlugin
	}
	return schema, nil
}

func testLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

var errUnknownPlugin = errSchema("unknown plugin")

type errSchema string

func (e errSchema) Error() string { return string(e) }

func newMigrateFixture(t *testing.T) (*store.Store, *Cipher) {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })

	key := make([]byte, KeySize)
	for i := range key {
		key[i] = byte(i + 3)
	}
	cipher, err := NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	return store.New(handle), cipher
}

func TestMigrateMovesPlaintextSecretsOutOfConfig(t *testing.T) {
	ctx := context.Background()
	st, cipher := newMigrateFixture(t)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "redis", Kind: model.KindPlugin, PluginID: "check-redis", Target: "127.0.0.1:6379",
		Config: json.RawMessage(`{"host":"127.0.0.1","password":"hunter2","auth":{"pass":"s3cret","user":"ops"}}`),
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	channelID, err := st.CreateChannel(ctx, model.NotificationChannel{
		Name: "ding", Type: model.ChannelPlugin, PluginID: "dingtalk",
		Config: json.RawMessage(`{"host":"oapi.dingtalk.com","password":"token-1"}`),
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}

	schemas := fakeSchemas{"check-redis": json.RawMessage(migrateSchema), "dingtalk": json.RawMessage(migrateSchema)}
	if err := Migrate(ctx, st, schemas, cipher, testLogger()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	monitor, err := st.GetMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("GetMonitor: %v", err)
	}
	if got := string(monitor.Config); got != `{"auth":{"user":"ops"},"host":"127.0.0.1"}` {
		t.Fatalf("monitor config = %s", got)
	}
	channel, err := st.GetChannel(ctx, channelID)
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if got := string(channel.Config); got != `{"host":"oapi.dingtalk.com"}` {
		t.Fatalf("channel config = %s", got)
	}

	resolver := NewResolver(st, cipher)
	merged, err := resolver.Monitor(ctx, monitor)
	if err != nil {
		t.Fatalf("resolve monitor: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(merged, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	auth, _ := doc["auth"].(map[string]any)
	if doc["password"] != "hunter2" || auth["pass"] != "s3cret" || auth["user"] != "ops" {
		t.Fatalf("merged = %s", merged)
	}

	// A second pass has nothing left to move and changes nothing.
	if err := Migrate(ctx, st, schemas, cipher, testLogger()); err != nil {
		t.Fatalf("Migrate again: %v", err)
	}
	again, err := st.GetMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("GetMonitor: %v", err)
	}
	if string(again.Config) != string(monitor.Config) {
		t.Fatalf("second pass rewrote the config: %s", again.Config)
	}
	rows, err := st.ListConfigSecrets(ctx, store.SecretOwnerMonitor, monitorID)
	if err != nil {
		t.Fatalf("ListConfigSecrets: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("stored secrets = %+v", rows)
	}
}

func TestMigrateLeavesUnrelatedDocumentsAlone(t *testing.T) {
	ctx := context.Background()
	st, cipher := newMigrateFixture(t)

	id, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "tcp", Kind: model.KindTCP, Target: "127.0.0.1:9",
		Config: json.RawMessage(`{"password":"not-a-plugin-secret"}`),
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	orphan, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "orphan", Kind: model.KindPlugin, PluginID: "removed", Target: "x",
		Config: json.RawMessage(`{"password":"keep-me"}`),
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	schemas := fakeSchemas{"check-redis": json.RawMessage(migrateSchema)}
	if err := Migrate(ctx, st, schemas, cipher, testLogger()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	for _, id := range []int64{id, orphan} {
		monitor, err := st.GetMonitor(ctx, id)
		if err != nil {
			t.Fatalf("GetMonitor: %v", err)
		}
		if string(monitor.Config) == "" || !json.Valid(monitor.Config) {
			t.Fatalf("config = %s", monitor.Config)
		}
		rows, err := st.ListConfigSecrets(ctx, store.SecretOwnerMonitor, id)
		if err != nil {
			t.Fatalf("ListConfigSecrets: %v", err)
		}
		if len(rows) != 0 {
			t.Fatalf("monitor %d gained secrets: %+v", id, rows)
		}
	}
}
