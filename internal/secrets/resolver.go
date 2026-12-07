package secrets

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// Resolver merges the stored secrets of a monitor or channel back into its
// configuration document. The plugin runtime and the probes need that full
// document; the API never sees it.
type Resolver struct {
	store  *store.Store
	cipher *Cipher
}

// NewResolver builds a resolver over the store and the master key.
func NewResolver(st *store.Store, cipher *Cipher) *Resolver {
	return &Resolver{store: st, cipher: cipher}
}

// Monitor returns the monitor configuration with its secrets merged in.
func (r *Resolver) Monitor(ctx context.Context, m model.Monitor) (json.RawMessage, error) {
	return r.resolve(ctx, store.SecretOwnerMonitor, m.ID, m.Config)
}

// Channel returns the channel configuration with its secrets merged in.
func (r *Resolver) Channel(ctx context.Context, ch model.NotificationChannel) (json.RawMessage, error) {
	return r.resolve(ctx, store.SecretOwnerChannel, ch.ID, ch.Config)
}

func (r *Resolver) resolve(ctx context.Context, ownerType string, ownerID int64, config json.RawMessage) (json.RawMessage, error) {
	stored, err := r.store.ListConfigSecrets(ctx, ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	if len(stored) == 0 {
		return config, nil
	}

	doc := map[string]any{}
	if len(config) > 0 {
		if err := json.Unmarshal(config, &doc); err != nil {
			return nil, fmt.Errorf("secrets: parse %s %d config: %w", ownerType, ownerID, err)
		}
	}

	values := make(map[string]string, len(stored))
	for _, secret := range stored {
		plaintext, err := r.cipher.Decrypt(secret.Ciphertext, AAD(ownerType, ownerID, secret.Key))
		if err != nil {
			return nil, fmt.Errorf("secrets: %s %d: %s: %w", ownerType, ownerID, secret.Key, err)
		}
		values[secret.Key] = plaintext
	}

	merged, err := json.Marshal(manifest.MergeSecrets(doc, values))
	if err != nil {
		return nil, fmt.Errorf("secrets: encode %s %d config: %w", ownerType, ownerID, err)
	}
	return merged, nil
}
