package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/probe"
	"github.com/bangzi-dev/bangzi/internal/server"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// ProbeService manages remote probe registrations.
type ProbeService struct {
	store *store.Store
}

// NewProbeService builds the service.
func NewProbeService(st *store.Store) *ProbeService {
	return &ProbeService{store: st}
}

// List returns every registered probe.
func (s *ProbeService) List(ctx context.Context) ([]model.Probe, error) {
	return s.store.ListProbes(ctx)
}

// Register creates a probe and returns its token exactly once. Only the hash
// is stored, so a lost token means registering the probe again.
func (s *ProbeService) Register(ctx context.Context, name, location string) (model.Probe, string, error) {
	token, err := newToken()
	if err != nil {
		return model.Probe{}, "", err
	}
	id, err := newProbeID()
	if err != nil {
		return model.Probe{}, "", err
	}

	record := store.Probe{
		Probe: model.Probe{
			ID:              id,
			Name:            name,
			Location:        location,
			ProtocolVersion: probe.ProtocolVersion,
			Enabled:         true,
		},
		TokenHash: probe.HashToken(token),
	}
	if err := s.store.CreateProbe(ctx, record); err != nil {
		return model.Probe{}, "", err
	}

	created, err := s.store.GetProbe(ctx, id)
	if err != nil {
		return model.Probe{}, "", err
	}
	return created.Probe, token, nil
}

// Remove deletes a probe registration.
func (s *ProbeService) Remove(ctx context.Context, id string) error {
	if _, err := s.store.GetProbe(ctx, id); err != nil {
		return err
	}
	return s.store.DeleteProbe(ctx, id)
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate probe token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func newProbeID() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate probe id: %w", err)
	}
	return "probe-" + hex.EncodeToString(buf), nil
}

var _ server.ProbeService = (*ProbeService)(nil)
