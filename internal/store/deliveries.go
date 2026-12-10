package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// DeliveryKeepPerChannel is how many deliveries one channel keeps. The number is
// the bound, not a setting: history is for debugging, not for archiving.
const DeliveryKeepPerChannel = 500

// RecordNotificationDelivery stores the final outcome of a notification.
func (s *Store) RecordNotificationDelivery(ctx context.Context, d model.NotificationDelivery) error {
	if d.At.IsZero() {
		d.At = time.Now().UTC()
	}
	if err := s.queries.CreateNotificationDelivery(ctx, dbgen.CreateNotificationDeliveryParams{
		ChannelID: d.ChannelID,
		MonitorID: d.MonitorID,
		EventType: d.EventType,
		At:        fmtTime(d.At),
		Attempts:  int64(d.Attempts),
		Ok:        boolToInt(d.OK),
		Error:     d.Error,
	}); err != nil {
		return fmt.Errorf("record notification delivery: %w", err)
	}
	return nil
}

// ListNotificationDeliveries returns the newest deliveries of one channel.
func (s *Store) ListNotificationDeliveries(ctx context.Context, channelID int64, limit int64) ([]model.NotificationDelivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	rows, err := s.queries.ListNotificationDeliveries(ctx, dbgen.ListNotificationDeliveriesParams{
		ChannelID: channelID,
		Limit:     limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list notification deliveries: %w", err)
	}
	out := make([]model.NotificationDelivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.NotificationDelivery{
			ID:          row.ID,
			ChannelID:   row.ChannelID,
			MonitorID:   row.MonitorID,
			MonitorName: row.MonitorName,
			EventType:   row.EventType,
			At:          parseTime(row.At),
			Attempts:    int(row.Attempts),
			OK:          intToBool(row.Ok),
			Error:       row.Error,
		})
	}
	return out, nil
}

// TrimNotificationDeliveries keeps only the newest keep rows of one channel.
func (s *Store) TrimNotificationDeliveries(ctx context.Context, channelID int64, keep int64) error {
	if keep <= 0 {
		keep = DeliveryKeepPerChannel
	}
	if err := s.queries.TrimNotificationDeliveries(ctx, dbgen.TrimNotificationDeliveriesParams{
		ChannelID:   channelID,
		ChannelID_2: channelID,
		Limit:       keep,
	}); err != nil {
		return fmt.Errorf("trim notification deliveries: %w", err)
	}
	return nil
}

// DeleteNotificationDeliveriesBefore prunes delivery history older than cutoff.
func (s *Store) DeleteNotificationDeliveriesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.queries.DeleteNotificationDeliveriesBefore(ctx, fmtTime(cutoff))
}
