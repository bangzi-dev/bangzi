package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/notify"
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
	out := make([]model.NotificationChannel, 0, len(channels))
	for _, ch := range channels {
		// A plugin whose directory was removed must not leave a channel behind
		// that fails on every notification.
		if ch.Type == model.ChannelPlugin && !s.pluginInstalled(r, ch.PluginID) {
			continue
		}
		out = append(out, s.redactChannel(r, ch))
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
	if err := s.validateChannel(r, channel); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	id, err := s.deps.Store.CreateChannel(r.Context(), channel)
	if err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	created, err := s.deps.Store.GetChannel(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	writeJSON(w, http.StatusCreated, s.redactChannel(r, created))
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
	channel.Config = mergeSecrets(existing.Config, channel.Config, s.secretKeys(r, channel))
	if err := s.validateChannel(r, channel); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.deps.Store.UpdateChannel(r.Context(), channel); err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	updated, err := s.deps.Store.GetChannel(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "channel")
		return
	}
	writeJSON(w, http.StatusOK, s.redactChannel(r, updated))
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
		return nil
	default:
		return fmt.Errorf("unknown channel type %q", ch.Type)
	}
}

// secretKeys returns the config keys the plugin marks as secrets.
func (s *Server) secretKeys(r *http.Request, ch model.NotificationChannel) map[string]struct{} {
	if ch.Type != model.ChannelPlugin || s.deps.Plugins == nil {
		return nil
	}
	detail, err := s.deps.Plugins.Get(r.Context(), ch.PluginID)
	if err != nil {
		return nil
	}
	return passwordFields(detail.ConfigSchema)
}

func (s *Server) redactChannel(r *http.Request, ch model.NotificationChannel) model.NotificationChannel {
	keys := s.secretKeys(r, ch)
	if len(keys) == 0 {
		return ch
	}
	var config map[string]any
	if err := json.Unmarshal(ch.Config, &config); err != nil {
		return ch
	}
	for key := range keys {
		if _, ok := config[key]; ok {
			config[key] = ""
		}
	}
	redacted, err := json.Marshal(config)
	if err != nil {
		return ch
	}
	ch.Config = redacted
	return ch
}

func mergeSecrets(existing, incoming json.RawMessage, keys map[string]struct{}) json.RawMessage {
	if len(keys) == 0 {
		return incoming
	}
	var stored, submitted map[string]any
	if err := json.Unmarshal(existing, &stored); err != nil {
		return incoming
	}
	if err := json.Unmarshal(incoming, &submitted); err != nil {
		return incoming
	}
	for key := range keys {
		value, present := submitted[key]
		if !present {
			continue
		}
		if text, ok := value.(string); ok && text == "" {
			if previous, ok := stored[key]; ok {
				submitted[key] = previous
			}
		}
	}
	merged, err := json.Marshal(submitted)
	if err != nil {
		return incoming
	}
	return merged
}

// passwordFields returns the property names a JSON Schema marks with
// format "password".
func passwordFields(schema json.RawMessage) map[string]struct{} {
	if len(schema) == 0 {
		return nil
	}
	var parsed struct {
		Properties map[string]struct {
			Format string `json:"format"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schema, &parsed); err != nil {
		return nil
	}
	keys := make(map[string]struct{})
	for name, prop := range parsed.Properties {
		if prop.Format == "password" {
			keys[name] = struct{}{}
		}
	}
	if len(keys) == 0 {
		return nil
	}
	return keys
}
