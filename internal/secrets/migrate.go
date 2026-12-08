package secrets

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// SchemaSource returns the configuration schema a plugin declares.
type SchemaSource interface {
	ConfigSchema(ctx context.Context, pluginID string) (json.RawMessage, error)
}

// Migrate moves plaintext secret values that are still inside configuration
// documents into config_secrets, so a database written before secrets were
// separated stops carrying them in the clear. It runs at every start and is
// idempotent: once a document has been stripped there is nothing left to move.
//
// Values are encrypted and stored before the document is rewritten, so a crash
// in between leaves a plaintext copy that the next start moves again rather
// than a secret that only exists in a half-written row.
func Migrate(ctx context.Context, st *store.Store, schemas SchemaSource, cipher *Cipher, logger *slog.Logger) error {
	if cipher == nil {
		logger.Warn("skipping the plugin secret migration: no secret key is available")
		return nil
	}

	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		return fmt.Errorf("list monitors: %w", err)
	}
	moved := 0
	for _, monitor := range monitors {
		count, err := migrateOwner(ctx, st, schemas, cipher, store.SecretOwnerMonitor, monitor.ID, monitor.PluginID, monitor.Config, func(config json.RawMessage) error {
			monitor.Config = config
			return st.UpdateMonitor(ctx, monitor)
		})
		if err != nil {
			return fmt.Errorf("migrate secrets of monitor %d: %w", monitor.ID, err)
		}
		moved += count
	}

	channels, err := st.ListChannels(ctx)
	if err != nil {
		return fmt.Errorf("list channels: %w", err)
	}
	for _, channel := range channels {
		count, err := migrateOwner(ctx, st, schemas, cipher, store.SecretOwnerChannel, channel.ID, channel.PluginID, channel.Config, func(config json.RawMessage) error {
			channel.Config = config
			return st.UpdateChannel(ctx, channel)
		})
		if err != nil {
			return fmt.Errorf("migrate secrets of channel %d: %w", channel.ID, err)
		}
		moved += count
	}

	if moved > 0 {
		logger.Info("moved plaintext plugin secrets into encrypted storage", "count", moved)
	}
	return nil
}

// migrateOwner handles one configuration document and returns how many secrets
// it moved. A document whose plugin is not installed is left alone, because
// without its schema there is no way to tell which paths are secret.
func migrateOwner(
	ctx context.Context,
	st *store.Store,
	schemas SchemaSource,
	cipher *Cipher,
	ownerType string,
	ownerID int64,
	pluginID string,
	config json.RawMessage,
	save func(json.RawMessage) error,
) (int, error) {
	if pluginID == "" || len(config) == 0 {
		return 0, nil
	}
	schema, err := schemas.ConfigSchema(ctx, pluginID)
	if err != nil || len(schema) == 0 {
		return 0, nil
	}
	paths := manifest.SecretPaths(schema)
	if len(paths) == 0 {
		return 0, nil
	}

	doc := map[string]any{}
	if err := json.Unmarshal(config, &doc); err != nil {
		// A document that is not an object has no dotted paths to move.
		return 0, nil
	}
	public, found := manifest.TakePaths(doc, paths)
	if len(found) == 0 {
		return 0, nil
	}

	sealed := make(map[string]string, len(found))
	for path, value := range found {
		text, ok := value.(string)
		if !ok || text == "" {
			// Only a non-empty string is a secret; anything else was never a
			// usable value and is dropped along with the key.
			continue
		}
		ciphertext, err := cipher.Encrypt(text, AAD(ownerType, ownerID, path))
		if err != nil {
			return 0, fmt.Errorf("encrypt %q: %w", path, err)
		}
		sealed[path] = ciphertext
	}

	if err := st.ApplyConfigSecrets(ctx, ownerType, ownerID, sealed, nil); err != nil {
		return 0, err
	}
	encoded, err := json.Marshal(public)
	if err != nil {
		return 0, fmt.Errorf("encode config: %w", err)
	}
	if err := save(encoded); err != nil {
		return 0, err
	}
	return len(sealed), nil
}
