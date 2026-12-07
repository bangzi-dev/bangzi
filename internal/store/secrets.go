package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
)

// Owner types for stored configuration secrets.
const (
	SecretOwnerMonitor = "monitor"
	SecretOwnerChannel = "channel"
)

// ConfigSecret is one encrypted configuration value, addressed by its dotted
// path inside the plugin configuration document.
type ConfigSecret struct {
	Key        string
	Ciphertext string
}

// ListConfigSecrets returns every stored secret of one owner.
func (s *Store) ListConfigSecrets(ctx context.Context, ownerType string, ownerID int64) ([]ConfigSecret, error) {
	rows, err := s.queries.ListConfigSecrets(ctx, dbgen.ListConfigSecretsParams{
		OwnerType: ownerType,
		OwnerID:   ownerID,
	})
	if err != nil {
		return nil, fmt.Errorf("list config secrets: %w", err)
	}
	out := make([]ConfigSecret, 0, len(rows))
	for _, row := range rows {
		out = append(out, ConfigSecret{Key: row.Key, Ciphertext: row.Ciphertext})
	}
	return out, nil
}

// ListConfigSecretKeys returns the paths that have a stored secret, without the
// ciphertexts, for callers that only need to know what is configured.
func (s *Store) ListConfigSecretKeys(ctx context.Context, ownerType string, ownerID int64) ([]string, error) {
	keys, err := s.queries.ListConfigSecretKeys(ctx, dbgen.ListConfigSecretKeysParams{
		OwnerType: ownerType,
		OwnerID:   ownerID,
	})
	if err != nil {
		return nil, fmt.Errorf("list config secret keys: %w", err)
	}
	return keys, nil
}

// ApplyConfigSecrets stores the given ciphertexts and removes the cleared
// paths in one transaction; paths in neither set keep their current value.
func (s *Store) ApplyConfigSecrets(ctx context.Context, ownerType string, ownerID int64, set map[string]string, clear []string) error {
	if len(set) == 0 && len(clear) == 0 {
		return nil
	}
	now := fmtTime(time.Now().UTC())
	return s.WithTx(ctx, func(q *dbgen.Queries) error {
		for key, ciphertext := range set {
			if err := q.UpsertConfigSecret(ctx, dbgen.UpsertConfigSecretParams{
				OwnerType:  ownerType,
				OwnerID:    ownerID,
				Key:        key,
				Ciphertext: ciphertext,
				CreatedAt:  now,
				UpdatedAt:  now,
			}); err != nil {
				return fmt.Errorf("store config secret %q: %w", key, err)
			}
		}
		for _, key := range clear {
			if err := q.DeleteConfigSecret(ctx, dbgen.DeleteConfigSecretParams{
				OwnerType: ownerType,
				OwnerID:   ownerID,
				Key:       key,
			}); err != nil {
				return fmt.Errorf("delete config secret %q: %w", key, err)
			}
		}
		return nil
	})
}
