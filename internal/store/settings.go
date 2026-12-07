package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// GetSetting reads a setting, returning fallback when the key is absent.
func (s *Store) GetSetting(ctx context.Context, key, fallback string) (string, error) {
	value, err := s.queries.GetSetting(ctx, key)
	if err != nil {
		if wrapNotFound(err) == ErrNotFound {
			return fallback, nil
		}
		return "", fmt.Errorf("get setting %s: %w", key, err)
	}
	return value, nil
}

// SetSetting writes a setting.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.queries.SetSetting(ctx, dbgen.SetSettingParams{Key: key, Value: value})
}

// ListSettings returns every setting.
func (s *Store) ListSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.queries.ListSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, nil
}

// DeleteSetting removes a setting.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	return s.queries.DeleteSetting(ctx, key)
}

// User is an administrator account.
type User struct {
	ID           int64
	Username     string
	PasswordHash string
	CreatedAt    time.Time
}

// CreateUser inserts an administrator account and returns its id.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash string) (int64, error) {
	id, err := s.queries.CreateUser(ctx, dbgen.CreateUserParams{
		Username:     username,
		PasswordHash: passwordHash,
		CreatedAt:    fmtTime(time.Now().UTC()),
	})
	if err != nil {
		return 0, fmt.Errorf("create user: %w", err)
	}
	return id, nil
}

// GetUserByUsername loads an administrator by name.
func (s *Store) GetUserByUsername(ctx context.Context, username string) (User, error) {
	row, err := s.queries.GetUserByUsername(ctx, username)
	if err != nil {
		return User{}, wrapNotFound(err)
	}
	return User{
		ID:           row.ID,
		Username:     row.Username,
		PasswordHash: row.PasswordHash,
		CreatedAt:    parseTime(row.CreatedAt),
	}, nil
}

// GetUser loads an administrator by id.
func (s *Store) GetUser(ctx context.Context, id int64) (User, error) {
	row, err := s.queries.GetUser(ctx, id)
	if err != nil {
		return User{}, wrapNotFound(err)
	}
	return User{
		ID:           row.ID,
		Username:     row.Username,
		PasswordHash: row.PasswordHash,
		CreatedAt:    parseTime(row.CreatedAt),
	}, nil
}

// CountUsers returns the number of administrator accounts.
func (s *Store) CountUsers(ctx context.Context) (int64, error) {
	return s.queries.CountUsers(ctx)
}

// UpdateUserPassword replaces the password hash of an administrator.
func (s *Store) UpdateUserPassword(ctx context.Context, id int64, passwordHash string) error {
	return s.queries.UpdateUserPassword(ctx, dbgen.UpdateUserPasswordParams{
		PasswordHash: passwordHash,
		ID:           id,
	})
}

// Probe is a registered remote check node together with its token hash.
type Probe struct {
	model.Probe
	TokenHash string
}

// CreateProbe registers a probe.
func (s *Store) CreateProbe(ctx context.Context, p Probe) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	return s.queries.CreateProbe(ctx, dbgen.CreateProbeParams{
		ID:              p.ID,
		Name:            p.Name,
		Location:        p.Location,
		TokenHash:       p.TokenHash,
		Version:         p.Version,
		ProtocolVersion: int64(p.ProtocolVersion),
		Enabled:         boolToInt(p.Enabled),
		CreatedAt:       fmtTime(p.CreatedAt),
	})
}

// GetProbe loads one probe including its token hash.
func (s *Store) GetProbe(ctx context.Context, id string) (Probe, error) {
	row, err := s.queries.GetProbe(ctx, id)
	if err != nil {
		return Probe{}, wrapNotFound(err)
	}
	return Probe{
		Probe: model.Probe{
			ID:              row.ID,
			Name:            row.Name,
			Location:        row.Location,
			Version:         row.Version,
			ProtocolVersion: int(row.ProtocolVersion),
			Enabled:         intToBool(row.Enabled),
			LastSeenAt:      parseTimePtr(row.LastSeenAt),
			CreatedAt:       parseTime(row.CreatedAt),
		},
		TokenHash: row.TokenHash,
	}, nil
}

// ListProbes returns every registered probe.
func (s *Store) ListProbes(ctx context.Context) ([]model.Probe, error) {
	rows, err := s.queries.ListProbes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list probes: %w", err)
	}
	out := make([]model.Probe, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.Probe{
			ID:              row.ID,
			Name:            row.Name,
			Location:        row.Location,
			Version:         row.Version,
			ProtocolVersion: int(row.ProtocolVersion),
			Enabled:         intToBool(row.Enabled),
			LastSeenAt:      parseTimePtr(row.LastSeenAt),
			CreatedAt:       parseTime(row.CreatedAt),
		})
	}
	return out, nil
}

// UpdateProbe changes the display fields of a probe.
func (s *Store) UpdateProbe(ctx context.Context, p model.Probe) error {
	return s.queries.UpdateProbe(ctx, dbgen.UpdateProbeParams{
		Name:     p.Name,
		Location: p.Location,
		Enabled:  boolToInt(p.Enabled),
		ID:       p.ID,
	})
}

// UpdateProbeHeartbeat records that a probe just checked in.
func (s *Store) UpdateProbeHeartbeat(ctx context.Context, id, version string, protocolVersion int, at time.Time) error {
	return s.queries.UpdateProbeHeartbeat(ctx, dbgen.UpdateProbeHeartbeatParams{
		Version:         version,
		ProtocolVersion: int64(protocolVersion),
		LastSeenAt:      fmtTimePtr(&at),
		ID:              id,
	})
}

// DeleteProbe removes a probe registration.
func (s *Store) DeleteProbe(ctx context.Context, id string) error {
	return s.queries.DeleteProbe(ctx, id)
}

// RecordPushPing stores the arrival time of an external heartbeat.
func (s *Store) RecordPushPing(ctx context.Context, monitorID int64, at time.Time, source string) error {
	return s.queries.UpsertPushState(ctx, dbgen.UpsertPushStateParams{
		MonitorID:      monitorID,
		LastPingAt:     fmtTime(at),
		LastPingSource: source,
	})
}

// GetPushPing returns the last heartbeat of a push monitor.
func (s *Store) GetPushPing(ctx context.Context, monitorID int64) (time.Time, string, error) {
	row, err := s.queries.GetPushState(ctx, monitorID)
	if err != nil {
		return time.Time{}, "", wrapNotFound(err)
	}
	return parseTime(row.LastPingAt), row.LastPingSource, nil
}

// GetProbeByTokenHash resolves a probe from the hash of its bearer token.
func (s *Store) GetProbeByTokenHash(ctx context.Context, tokenHash string) (Probe, error) {
	row, err := s.queries.GetProbeByTokenHash(ctx, tokenHash)
	if err != nil {
		return Probe{}, wrapNotFound(err)
	}
	return Probe{
		Probe: model.Probe{
			ID:              row.ID,
			Name:            row.Name,
			Location:        row.Location,
			Version:         row.Version,
			ProtocolVersion: int(row.ProtocolVersion),
			Enabled:         intToBool(row.Enabled),
			LastSeenAt:      parseTimePtr(row.LastSeenAt),
			CreatedAt:       parseTime(row.CreatedAt),
		},
		TokenHash: row.TokenHash,
	}, nil
}
