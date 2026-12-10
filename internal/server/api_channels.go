package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/notify"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/store"
)

type channelInput struct {
	Name     string            `json:"name"`
	Type     model.ChannelType `json:"type"`
	PluginID string            `json:"pluginId"`
	Config   json.RawMessage   `json:"config"`
	Enabled  *bool             `json:"enabled"`
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := s.deps.Store.ListChannels(r.Context())
	if err != nil {
		writeStoreError(w, err, "channels")
		return
	}
	out := make([]channelView, 0, len(channels))
	for _, ch := range channels {
		// A plugin whose directory was removed must not leave a channel behind
		// that fails on every notification.
		if ch.Type == model.ChannelPlugin && !s.pluginInstalled(r, ch.PluginID) {
			continue
		}
		out = append(out, s.channelView(r.Context(), ch))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) pluginInstalled(r *http.Request, pluginID string) bool {
	if pluginID == "" {
		return false
	}
	_, err := s.deps.Store.GetPlugin(r.Context(), pluginID)
	return err == nil
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var body channelInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	channel := model.NotificationChannel{
		Name:     strings.TrimSpace(body.Name),
		Type:     body.Type,
		PluginID: body.PluginID,
		Config:   body.Config,
		Enabled:  true,
	}
	if body.Enabled != nil {
		channel.Enabled = *body.Enabled
	}

	public, write, err := splitSecrets(channel.Config, s.secretPaths(r.Context(), channel.PluginID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	full, err := s.fullConfig(r.Context(), store.SecretOwnerChannel, 0, public, write)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	channel.Config = full
	if err := s.validateChannel(r, channel); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	channel.Config = public

	id, err := s.deps.Store.CreateChannel(r.Context(), channel)
	if err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	if err := s.applySecrets(r.Context(), store.SecretOwnerChannel, id, write); err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	created, err := s.deps.Store.GetChannel(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	writeJSON(w, http.StatusCreated, s.channelView(r.Context(), created))
}

func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.deps.Store.GetChannel(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "channel")
		return
	}

	var body channelInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	channel := model.NotificationChannel{
		ID:       id,
		Name:     strings.TrimSpace(body.Name),
		Type:     body.Type,
		PluginID: body.PluginID,
		Config:   body.Config,
		Enabled:  existing.Enabled,
	}
	if body.Enabled != nil {
		channel.Enabled = *body.Enabled
	}
	// Secret fields are never sent back to the UI, so an empty value on save
	// means "keep what is stored" rather than "erase it".
	public, write, err := splitSecrets(channel.Config, s.secretPaths(r.Context(), channel.PluginID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	full, err := s.fullConfig(r.Context(), store.SecretOwnerChannel, id, public, write)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	channel.Config = full
	if err := s.validateChannel(r, channel); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	channel.Config = public

	if err := s.deps.Store.UpdateChannel(r.Context(), channel); err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	if err := s.applySecrets(r.Context(), store.SecretOwnerChannel, id, write); err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	updated, err := s.deps.Store.GetChannel(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	writeJSON(w, http.StatusOK, s.channelView(r.Context(), updated))
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetChannel(r.Context(), id); err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	if err := s.deps.Store.DeleteChannel(r.Context(), id); err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.deps.Dispatcher == nil {
		writeError(w, http.StatusNotImplemented, "notifications are not available in this build")
		return
	}
	message, err := s.deps.Dispatcher.SendTest(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": message})
}

func validEndpointHost(host string) bool {
	if host == "" || strings.TrimSpace(host) != host || strings.ContainsAny(host, "/:@?#\\") || strings.Contains(host, "..") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func channelEndpoint(raw json.RawMessage, fields *manifest.EndpointFields) (string, int, error) {
	var config map[string]json.RawMessage
	if err := json.Unmarshal(raw, &config); err != nil {
		return "", 0, fmt.Errorf("decode endpoint configuration: %w", err)
	}
	var host string
	var port int
	if err := json.Unmarshal(config[fields.Host], &host); err != nil || !validEndpointHost(host) {
		return "", 0, fmt.Errorf("endpoint host %q is invalid", fields.Host)
	}
	if err := json.Unmarshal(config[fields.Port], &port); err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("endpoint port %q must be between 1 and 65535", fields.Port)
	}
	return host, port, nil
}

func (s *Server) validateChannel(r *http.Request, ch model.NotificationChannel) error {
	if ch.Name == "" {
		return fmt.Errorf("name is required")
	}
	switch ch.Type {
	case model.ChannelWebhook:
		if _, err := notify.ParseWebhookConfig(ch.Config); err != nil {
			return err
		}
		return nil
	case model.ChannelPlugin:
		if ch.PluginID == "" {
			return fmt.Errorf("pluginId is required for plugin channels")
		}
		if s.deps.Plugins == nil {
			return fmt.Errorf("plugin channels are not available in this build")
		}
		detail, err := s.deps.Plugins.Get(r.Context(), ch.PluginID)
		if err != nil {
			return fmt.Errorf("plugin %q is not installed", ch.PluginID)
		}
		if detail.Kind != string(model.PluginNotifier) {
			return fmt.Errorf("plugin %q is not a notifier", ch.PluginID)
		}
		if err := validateAgainstSchema(detail.ConfigSchema, ch.Config); err != nil {
			return err
		}
		if fields := detail.Permissions.EndpointFields; fields != nil {
			if _, _, err := channelEndpoint(ch.Config, fields); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown channel type %q", ch.Type)
	}
}
