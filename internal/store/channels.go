package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// CreateChannel inserts a notification channel and returns its id.
func (s *Store) CreateChannel(ctx context.Context, ch model.NotificationChannel) (int64, error) {
	now := time.Now().UTC()
	if ch.CreatedAt.IsZero() {
		ch.CreatedAt = now
	}
	ch.UpdatedAt = now

	id, err := s.queries.CreateChannel(ctx, dbgen.CreateChannelParams{
		Name:       ch.Name,
		Type:       string(ch.Type),
		PluginID:   ch.PluginID,
		ConfigJson: marshalJSONObject(ch.Config),
		Enabled:    boolToInt(ch.Enabled),
		CreatedAt:  fmtTime(ch.CreatedAt),
		UpdatedAt:  fmtTime(ch.UpdatedAt),
	})
	if err != nil {
		return 0, fmt.Errorf("create channel: %w", err)
	}
	return id, nil
}

// GetChannel loads one channel by id.
func (s *Store) GetChannel(ctx context.Context, id int64) (model.NotificationChannel, error) {
	row, err := s.queries.GetChannel(ctx, id)
	if err != nil {
		return model.NotificationChannel{}, wrapNotFound(err)
	}
	return channelFromRow(row), nil
}

// ListChannels returns every channel ordered by id.
func (s *Store) ListChannels(ctx context.Context) ([]model.NotificationChannel, error) {
	rows, err := s.queries.ListChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	return channelsFromRows(rows), nil
}

// ListEnabledChannels returns the channels that should receive notifications.
func (s *Store) ListEnabledChannels(ctx context.Context) ([]model.NotificationChannel, error) {
	rows, err := s.queries.ListEnabledChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list enabled channels: %w", err)
	}
	return channelsFromRows(rows), nil
}

// UpdateChannel overwrites a channel definition.
func (s *Store) UpdateChannel(ctx context.Context, ch model.NotificationChannel) error {
	ch.UpdatedAt = time.Now().UTC()
	return s.queries.UpdateChannel(ctx, dbgen.UpdateChannelParams{
		Name:       ch.Name,
		Type:       string(ch.Type),
		PluginID:   ch.PluginID,
		ConfigJson: marshalJSONObject(ch.Config),
		Enabled:    boolToInt(ch.Enabled),
		UpdatedAt:  fmtTime(ch.UpdatedAt),
		ID:         ch.ID,
	})
}

// DeleteChannel removes a channel together with its stored secrets.
func (s *Store) DeleteChannel(ctx context.Context, id int64) error {
	return s.WithTx(ctx, func(q *dbgen.Queries) error {
		if err := q.DeleteConfigSecretsForOwner(ctx, dbgen.DeleteConfigSecretsForOwnerParams{
			OwnerType: SecretOwnerChannel,
			OwnerID:   id,
		}); err != nil {
			return fmt.Errorf("delete channel secrets: %w", err)
		}
		return q.DeleteChannel(ctx, id)
	})
}

func channelFromRow(row dbgen.NotificationChannel) model.NotificationChannel {
	return model.NotificationChannel{
		ID:        row.ID,
		Name:      row.Name,
		Type:      model.ChannelType(row.Type),
		PluginID:  row.PluginID,
		Config:    unmarshalJSONObject(row.ConfigJson),
		Enabled:   intToBool(row.Enabled),
		CreatedAt: parseTime(row.CreatedAt),
		UpdatedAt: parseTime(row.UpdatedAt),
	}
}

func channelsFromRows(rows []dbgen.NotificationChannel) []model.NotificationChannel {
	out := make([]model.NotificationChannel, 0, len(rows))
	for _, row := range rows {
		out = append(out, channelFromRow(row))
	}
	return out
}
