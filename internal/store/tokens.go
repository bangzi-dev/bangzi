package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// CreateAPIToken stores a token by the hash of its secret and returns the
// record without it.
func (s *Store) CreateAPIToken(ctx context.Context, name, tokenHash string, expiresAt *time.Time) (model.APIToken, error) {
	now := time.Now().UTC()
	id, err := s.queries.CreateAPIToken(ctx, dbgen.CreateAPITokenParams{
		Name:      name,
		TokenHash: tokenHash,
		CreatedAt: fmtTime(now),
		ExpiresAt: fmtTimePtr(expiresAt),
	})
	if err != nil {
		return model.APIToken{}, fmt.Errorf("create api token: %w", err)
	}
	return model.APIToken{ID: id, Name: name, CreatedAt: now, ExpiresAt: expiresAt}, nil
}

// ListAPITokens returns every token, newest first, without any secret.
func (s *Store) ListAPITokens(ctx context.Context) ([]model.APIToken, error) {
	rows, err := s.queries.ListAPITokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	out := make([]model.APIToken, 0, len(rows))
	for _, row := range rows {
		out = append(out, apiTokenFromRow(row))
	}
	return out, nil
}

// APITokenByHash finds the token a presented secret belongs to, or ErrNotFound.
func (s *Store) APITokenByHash(ctx context.Context, tokenHash string) (model.APIToken, error) {
	row, err := s.queries.GetAPITokenByHash(ctx, tokenHash)
	if err != nil {
		return model.APIToken{}, wrapNotFound(err)
	}
	return apiTokenFromRow(row), nil
}

// TouchAPIToken records that a token was used.
func (s *Store) TouchAPIToken(ctx context.Context, id int64, at time.Time) error {
	return s.queries.TouchAPIToken(ctx, dbgen.TouchAPITokenParams{
		LastUsedAt: fmtTimePtr(&at),
		ID:         id,
	})
}

// DeleteAPIToken revokes a token.
func (s *Store) DeleteAPIToken(ctx context.Context, id int64) error {
	return s.queries.DeleteAPIToken(ctx, id)
}

func apiTokenFromRow(row dbgen.ApiToken) model.APIToken {
	return model.APIToken{
		ID:         row.ID,
		Name:       row.Name,
		CreatedAt:  parseTime(row.CreatedAt),
		LastUsedAt: parseTimePtr(row.LastUsedAt),
		ExpiresAt:  parseTimePtr(row.ExpiresAt),
	}
}
